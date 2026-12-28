// Package main is a CLI tool that generates the emoji_map.json file from the
// upstream gemoji source and applies manual corrections from emoji_map_overrides.json.
package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	defaultURL        = "https://raw.githubusercontent.com/github/gemoji/master/db/emoji.json"
	overridesFileName = "emoji_map_overrides.json"
	filePermissions   = 0600
	maxResponseSize   = 10 << 20 // 10MB
	maxKeyWords       = 8        // must match strategies.go maxKeyLength
)

// Emoji represents a single entry from the upstream gemoji source.
type Emoji struct {
	Emoji       string   `json:"emoji"`
	Description string   `json:"description"`
	Aliases     []string `json:"aliases"`
	Tags        []string `json:"tags"`
}

// Overrides holds manual corrections to apply on top of the generated emoji map.
// All sections are optional.
type Overrides struct {
	// Add merges new emoji entries into the map. If a key already exists its
	// emoji list is extended (duplicates skipped). Prepend semantics are used so
	// the first emoji in the slice has the highest priority.
	Add map[string][]string `json:"add"`
	// Override replaces the emoji list for a key entirely.
	Override map[string][]string `json:"override"`
	// Remove deletes keys from the map.
	Remove []string `json:"remove"`
}

func main() {
	outputPath := flag.String("output-path", "", "defines where the emoji map will be stored")
	flag.Parse()
	generateMap(*outputPath)
}

func generateMap(outputPath string) {
	if !isOutputPathValid(outputPath) {
		log.Fatal("'-output-path' flag is required")
	}
	emojiMap := generateEmojiMap(defaultURL)

	overridesPath := filepath.Join(filepath.Dir(outputPath), overridesFileName)
	overrides := loadOverrides(overridesPath)
	applyOverrides(emojiMap, overrides)

	storeMapToJSON(emojiMap, outputPath)
	log.Printf("emoji map generated and stored at: %s\n", outputPath)

	maxKeyLength, longestKey := getMaxWordsInKey(emojiMap)
	log.Printf("longest key '%s' was '%d' words long\n", longestKey, maxKeyLength)
}

func isOutputPathValid(outputPath string) bool {
	return outputPath != ""
}

// loadOverrides reads the overrides file at path. If the file does not exist an
// empty Overrides is returned silently; any other error is fatal.
func loadOverrides(path string) Overrides {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Overrides{}
	}
	if err != nil {
		log.Fatalf("error reading overrides file: %v\n", err)
	}

	var ov Overrides
	if err := json.Unmarshal(data, &ov); err != nil {
		log.Fatalf("error parsing overrides file: %v\n", err)
	}
	return ov
}

// applyOverrides merges ov into emojiMap in order: Add, Override, Remove.
func applyOverrides(emojiMap map[string][]string, ov Overrides) {
	addCount, overrideCount, removeCount := 0, 0, 0

	for key, emojis := range ov.Add {
		sanitized := strings.ReplaceAll(strings.ToLower(key), "_", " ")
		warnIfTooManyWords(sanitized)
		for _, emoji := range emojis {
			addToMap(emojiMap, sanitized, emoji, true)
		}
		addCount++
	}

	for key, emojis := range ov.Override {
		sanitized := strings.ReplaceAll(strings.ToLower(key), "_", " ")
		warnIfTooManyWords(sanitized)
		emojiMap[sanitized] = emojis
		overrideCount++
	}

	for _, key := range ov.Remove {
		sanitized := strings.ReplaceAll(strings.ToLower(key), "_", " ")
		delete(emojiMap, sanitized)
		removeCount++
	}

	log.Printf("overrides applied: %d added, %d overridden, %d removed\n", addCount, overrideCount, removeCount)
}

// warnIfTooManyWords logs a warning when a key exceeds maxKeyWords words, since
// such keys will never match at runtime (strategies.go caps lookup at maxKeyWords).
func warnIfTooManyWords(key string) {
	if len(strings.Split(key, " ")) > maxKeyWords {
		log.Printf("warning: override key %q has more than %d words and will never match at runtime\n", key, maxKeyWords)
	}
}

func storeMapToJSON(emojiMap map[string][]string, filePath string) {
	data, err := json.MarshalIndent(emojiMap, "", "  ")
	if err != nil {
		log.Fatal(err)
	}

	err = os.WriteFile(filePath, data, filePermissions)
	if err != nil {
		log.Fatal(err)
	}
}

func generateEmojiMap(url string) map[string][]string {
	resp, err := http.Get(url) //nolint:noctx // This is a CLI tool, context not needed
	if err != nil {
		log.Fatalf("error fetching data: %v\n", err)
	}

	// Check HTTP status code for security
	if resp.StatusCode != http.StatusOK {
		if err := resp.Body.Close(); err != nil {
			log.Printf("error closing response body: %v\n", err)
		}
		log.Fatalf("HTTP request failed with status: %d", resp.StatusCode)
	}

	// Limit response size to prevent memory exhaustion attacks
	limitedReader := io.LimitReader(resp.Body, maxResponseSize)

	data, err := io.ReadAll(limitedReader)
	if err := resp.Body.Close(); err != nil { // Close immediately after reading
		log.Printf("error closing response body: %v\n", err)
	}
	if err != nil {
		log.Fatalf("error reading response body: %v\n", err)
	}

	var emojis []Emoji
	err = json.Unmarshal(data, &emojis)
	if err != nil {
		log.Fatalf("error unmarshaling JSON: %v\n", err)
	}

	emojiMap := make(map[string][]string)
	for _, emoji := range emojis {
		addToMap(emojiMap, strings.ToLower(emoji.Description), emoji.Emoji, true)
		for _, alias := range emoji.Aliases {
			addToMap(emojiMap, strings.ToLower(alias), emoji.Emoji, true)
		}
		for _, tag := range emoji.Tags {
			addToMap(emojiMap, strings.ToLower(tag), emoji.Emoji, false)
		}
	}

	return emojiMap
}

func getMaxWordsInKey(emojiMap map[string][]string) (maxWords int, longestKey string) {
	maxWords = 0
	longestKey = ""

	for key := range emojiMap {
		words := strings.Split(key, " ")
		numberOfWords := len(words)
		if numberOfWords > maxWords {
			maxWords = numberOfWords
			longestKey = key
		}
	}
	return maxWords, longestKey
}

func addToMap(m map[string][]string, key, emoji string, prepend bool) {
	sanitizedKey := strings.ReplaceAll(key, "_", " ")

	if _, ok := m[sanitizedKey]; !ok {
		m[sanitizedKey] = []string{}
	}

	if slices.Contains(m[sanitizedKey], emoji) {
		return
	}

	if prepend {
		m[sanitizedKey] = append([]string{emoji}, m[sanitizedKey]...)
	} else {
		m[sanitizedKey] = append(m[sanitizedKey], emoji)
	}
}

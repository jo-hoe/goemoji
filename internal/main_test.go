package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func Test_generateEmojiMap(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte(`
		[
			{
				"emoji": "😀",
				"description": "grinning face",
				"category": "Smileys & Emotion",
				"aliases": [
					"grinning_face"
				],
				"tags": [
					"smile",
					"happy"
				],
				"unicode_version": "6.1",
				"ios_version": "6.0"
			},
			{
				"emoji": "🍽️",
				"description": "fork and knife with plate",
				"category": "Food & Drink",
				"aliases": [
					"plate_with_cutlery"
				],
				"tags": [
					"dining",
					"dinner"
				],
				"unicode_version": "7.0",
				"ios_version": "9.1"
			}
		]`))

		if err != nil {
			t.Error(err)
		}
	}))
	defer ts.Close()

	apiURL := ts.URL

	result := generateEmojiMap(apiURL)
	expectedNumberOfElements := 7
	if len(result) != expectedNumberOfElements {
		t.Errorf("Expected %d emojis, got %d", expectedNumberOfElements, len(result))
	}

	notAllowedCharacter := "_"
	for key := range result {
		if strings.Contains(key, notAllowedCharacter) {
			t.Errorf("key '%s' should not contain '%s'", key, notAllowedCharacter)
		}
	}
}

func Test_loadOverrides_MissingFile(t *testing.T) {
	ov := loadOverrides(filepath.Join(os.TempDir(), "does_not_exist_overrides.json"))

	if len(ov.Add) != 0 || len(ov.Override) != 0 || len(ov.Remove) != 0 {
		t.Errorf("expected empty Overrides for missing file, got %+v", ov)
	}
}

func Test_loadOverrides_ValidFile(t *testing.T) {
	content := `{
		"add":      {"pickle": ["🥒"]},
		"override": {"smile": ["😄"]},
		"remove":   ["deprecated key"]
	}`
	f, err := os.CreateTemp("", "overrides_*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Remove(f.Name()); err != nil {
			t.Logf("failed to remove temp file: %v", err)
		}
	}()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	ov := loadOverrides(f.Name())

	if len(ov.Add) != 1 || ov.Add["pickle"][0] != "🥒" {
		t.Errorf("unexpected Add section: %v", ov.Add)
	}
	if len(ov.Override) != 1 || ov.Override["smile"][0] != "😄" {
		t.Errorf("unexpected Override section: %v", ov.Override)
	}
	if len(ov.Remove) != 1 || ov.Remove[0] != "deprecated key" {
		t.Errorf("unexpected Remove section: %v", ov.Remove)
	}
}

func Test_applyOverrides_Add_NewKey(t *testing.T) {
	m := map[string][]string{"smile": {"😄"}}
	ov := Overrides{Add: map[string][]string{"pickle": {"🥒"}}}

	applyOverrides(m, ov)

	if len(m["pickle"]) != 1 || m["pickle"][0] != "🥒" {
		t.Errorf("expected pickle to be added, got %v", m["pickle"])
	}
	// existing key untouched
	if m["smile"][0] != "😄" {
		t.Errorf("existing key should be untouched, got %v", m["smile"])
	}
}

func Test_applyOverrides_Add_MergesExistingKey(t *testing.T) {
	m := map[string][]string{"smile": {"😄"}}
	ov := Overrides{Add: map[string][]string{"smile": {"🙂"}}}

	applyOverrides(m, ov)

	if len(m["smile"]) != 2 {
		t.Errorf("expected 2 emojis for smile, got %v", m["smile"])
	}
}

func Test_applyOverrides_Add_NoDuplicates(t *testing.T) {
	m := map[string][]string{"smile": {"😄"}}
	ov := Overrides{Add: map[string][]string{"smile": {"😄"}}}

	applyOverrides(m, ov)

	if len(m["smile"]) != 1 {
		t.Errorf("expected no duplicate, got %v", m["smile"])
	}
}

func Test_applyOverrides_Override(t *testing.T) {
	m := map[string][]string{"smile": {"😄", "😃"}}
	ov := Overrides{Override: map[string][]string{"smile": {"🙂"}}}

	applyOverrides(m, ov)

	if len(m["smile"]) != 1 || m["smile"][0] != "🙂" {
		t.Errorf("expected override to replace list, got %v", m["smile"])
	}
}

func Test_applyOverrides_Remove(t *testing.T) {
	m := map[string][]string{"smile": {"😄"}, "laugh": {"🤣"}}
	ov := Overrides{Remove: []string{"smile"}}

	applyOverrides(m, ov)

	if _, exists := m["smile"]; exists {
		t.Errorf("expected 'smile' to be removed")
	}
	if _, exists := m["laugh"]; !exists {
		t.Errorf("expected 'laugh' to remain")
	}
}

func Test_applyOverrides_KeySanitization(t *testing.T) {
	m := map[string][]string{}
	// underscore in key should be converted to space
	ov := Overrides{Add: map[string][]string{"some_key": {"🔑"}}}

	applyOverrides(m, ov)

	if _, exists := m["some key"]; !exists {
		t.Errorf("expected underscore to be replaced with space, map keys: %v", getKeys(m))
	}
}

func Test_applyOverrides_EmptyOverrides(t *testing.T) {
	m := map[string][]string{"smile": {"😄"}}
	original, _ := json.Marshal(m)

	applyOverrides(m, Overrides{})

	after, _ := json.Marshal(m)
	if !bytes.Equal(original, after) {
		t.Errorf("empty overrides should not change the map")
	}
}

func getKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

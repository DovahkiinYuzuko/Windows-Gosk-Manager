package i18n

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestI18nKeyParityAllLocales(t *testing.T) {
	var enMap map[string]string
	enBytes, err := localeFS.ReadFile("locales/en.json")
	if err != nil {
		t.Fatalf("read en.json: %v", err)
	}
	if err := json.Unmarshal(enBytes, &enMap); err != nil {
		t.Fatalf("parse en.json: %v", err)
	}
	for k, v := range enMap {
		if v == "" {
			t.Errorf("en.json has empty value for key %q", k)
		}
	}

	entries, err := localeFS.ReadDir("locales")
	if err != nil {
		t.Fatalf("readdir locales: %v", err)
	}
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".json") || name == "en.json" {
			continue
		}
		raw, err := localeFS.ReadFile("locales/" + name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var locMap map[string]string
		if err := json.Unmarshal(raw, &locMap); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for k := range enMap {
			if v, ok := locMap[k]; !ok || v == "" {
				t.Errorf("%s missing or empty key %q", name, k)
			}
		}
		for k := range locMap {
			if _, ok := enMap[k]; !ok {
				t.Errorf("%s has extra key %q not in en.json (SSoT)", name, k)
			}
		}
	}
}

func TestLocaleCandidatesAndFallback(t *testing.T) {
	if got := localeCandidates("ja-JP"); !slices.Equal(got, []string{"ja-jp", "ja"}) {
		t.Fatalf("unexpected candidates for ja-JP: %#v", got)
	}
	if got := localeCandidates("zh_TW.UTF-8"); !slices.Equal(got, []string{"zh-tw", "zh"}) {
		t.Fatalf("unexpected candidates for zh_TW.UTF-8: %#v", got)
	}

	trJA := NewI18n("ja-JP")
	if trJA.Lang != "ja" {
		t.Fatalf("expected ja-JP to resolve to ja, got %q", trJA.Lang)
	}
	trUnknown := NewI18n("xx-YY")
	if trUnknown.Lang != "en" {
		t.Fatalf("expected unknown locale to fall back to en, got %q", trUnknown.Lang)
	}
}

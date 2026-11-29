package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed locales/*.json
var localeFS embed.FS

type I18n struct {
	Lang string
	msgs map[string]string
}

// localeCandidates は "zh_TW.UTF-8" や "ja-JP" のような入力から
// 探索するロケール候補（例: ["zh-tw", "zh"]）を優先順に返す。
func localeCandidates(raw string) []string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return nil
	}
	if i := strings.IndexAny(s, ".@"); i > 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "_", "-")
	if s == "" || s == "c" || s == "posix" {
		return nil
	}
	out := []string{s}
	if idx := strings.IndexByte(s, '-'); idx > 0 {
		primary := s[:idx]
		if primary != "" && primary != s {
			out = append(out, primary)
		}
	}
	return out
}

func NewI18n(requested string) *I18n {
	raw := strings.TrimSpace(requested)
	if raw == "" {
		raw = DetectSystemLang()
	}

	msgs := make(map[string]string, 64)
	// 常に英語（SSoT）をベースとして読み込み、未翻訳キーの空文字を防ぐ
	if data, err := localeFS.ReadFile("locales/en.json"); err == nil {
		_ = json.Unmarshal(data, &msgs)
	}

	resolved := "en"
	for _, cand := range localeCandidates(raw) {
		if cand == "en" {
			resolved = "en"
			break
		}
		if data, err := localeFS.ReadFile("locales/" + cand + ".json"); err == nil {
			var overlay map[string]string
			if err := json.Unmarshal(data, &overlay); err == nil {
				for k, v := range overlay {
					msgs[k] = v
				}
				resolved = cand
				break
			}
		}
	}
	return &I18n{Lang: resolved, msgs: msgs}
}

func (tr *I18n) T(key string) string {
	if tr == nil {
		return key
	}
	if v, ok := tr.msgs[key]; ok {
		return v
	}
	return key
}

func (tr *I18n) Tf(key string, args ...any) string {
	return fmt.Sprintf(tr.T(key), args...)
}

//go:build !windows

package i18n

import (
	"os"
	"strings"
)

// DetectSystemLang は POSIX 環境変数（LC_ALL / LC_MESSAGES / LANG）からロケール名を返す。
func DetectSystemLang() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			continue
		}
		if i := strings.IndexAny(v, ".@"); i > 0 {
			v = v[:i]
		}
		lower := strings.ToLower(v)
		if lower == "c" || lower == "posix" {
			continue
		}
		return strings.ReplaceAll(v, "_", "-")
	}
	return "en"
}

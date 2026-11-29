//go:build windows

package i18n

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const localeNameMaxLength = 85

var procGetUserDefaultLocaleName = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")

// DetectSystemLang は Windows のユーザー既定ロケール名（例: "ja-JP", "ko-KR", "zh-TW"）を返す。
func DetectSystemLang() string {
	if procGetUserDefaultLocaleName.Find() != nil {
		return "en"
	}
	buf := make([]uint16, localeNameMaxLength)
	r, _, _ := procGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if r == 0 {
		return "en"
	}
	if s := windows.UTF16ToString(buf[:r]); s != "" {
		return s
	}
	return "en"
}

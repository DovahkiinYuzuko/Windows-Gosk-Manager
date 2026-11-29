package sys

import (
	"slices"
	"strings"
	"testing"
)

func TestBuildAdminLaunchCommand(t *testing.T) {
	target, args := buildAdminLaunchCommand(
		`C:\Users\me\AppData\Local\Microsoft\WindowsApps\wt.exe`,
		`C:\work\gosk.exe`,
		`C:\work`,
		[]string{"--debug", "--lang", "ja"},
	)
	if !strings.HasSuffix(target, "wt.exe") {
		t.Fatalf("expected wt.exe target, got %q", target)
	}
	wantWT := []string{"-d", `C:\work`, "--", `C:\work\gosk.exe`, "--debug", "--lang", "ja"}
	if !slices.Equal(args, wantWT) {
		t.Fatalf("unexpected wt args: got %#v want %#v", args, wantWT)
	}

	// wt.exe が見つからない環境は従来の直接起動へフォールバック
	fbTarget, fbArgs := buildAdminLaunchCommand("", `C:\work\gosk.exe`, `C:\work`, []string{"--lang", "en"})
	if fbTarget != `C:\work\gosk.exe` {
		t.Fatalf("expected direct exe fallback, got %q", fbTarget)
	}
	if !slices.Equal(fbArgs, []string{"--lang", "en"}) {
		t.Fatalf("unexpected fallback args: %#v", fbArgs)
	}
}

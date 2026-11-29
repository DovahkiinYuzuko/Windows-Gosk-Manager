package sys

// buildAdminLaunchCommand は管理者昇格再起動時の実行対象と引数スライスを組み立てる。
// Windows Terminal (wt.exe) が利用可能な場合は wt.exe 経由で通常サイズのウィンドウとして起動し、
// 見つからない場合のみ従来の exe 直接起動へフォールバックする。
func buildAdminLaunchCommand(wtPath, exe, cwd string, origArgs []string) (target string, args []string) {
	if wtPath != "" {
		out := make([]string, 0, len(origArgs)+4)
		if cwd != "" {
			out = append(out, "-d", cwd)
		}
		out = append(out, "--", exe)
		out = append(out, origArgs...)
		return wtPath, out
	}
	out := make([]string, len(origArgs))
	copy(out, origArgs)
	return exe, out
}

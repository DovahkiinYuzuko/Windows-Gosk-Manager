//go:build windows

package sys

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ErrAccessDenied     = errors.New("access denied")
	ErrProcessRecycled  = errors.New("process already exited or pid recycled")
	ErrCreateTimeVerify = errors.New("could not verify process creation time")
)

func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// EnableDebugPrivilege は管理者権限時に SeDebugPrivilege をベストエフォートで有効化する。
func EnableDebugPrivilege() bool {
	var token windows.Token
	err := windows.OpenProcessToken(
		windows.CurrentProcess(),
		windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY,
		&token,
	)
	if err != nil {
		return false
	}
	defer token.Close()

	var luid windows.LUID
	namePtr, err := windows.UTF16PtrFromString("SeDebugPrivilege")
	if err != nil {
		return false
	}
	if err := windows.LookupPrivilegeValue(nil, namePtr, &luid); err != nil {
		return false
	}

	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{
			{
				Luid:       luid,
				Attributes: windows.SE_PRIVILEGE_ENABLED,
			},
		},
	}
	err = windows.AdjustTokenPrivileges(token, false, &tp, uint32(unsafe.Sizeof(tp)), nil, nil)
	if err != nil || errors.Is(err, windows.ERROR_NOT_ALL_ASSIGNED) {
		return false
	}
	return true
}

func findWindowsTerminal() string {
	if p, err := exec.LookPath("wt.exe"); err == nil && p != "" {
		return p
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidate := filepath.Join(localAppData, "Microsoft", "WindowsApps", "wt.exe")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func RelaunchAsAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()

	wtPath := findWindowsTerminal()
	target, launchArgs := buildAdminLaunchCommand(wtPath, exe, cwd, os.Args[1:])
	params := windows.ComposeCommandLine(launchArgs)

	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	cwdPtr, err := windows.UTF16PtrFromString(cwd)
	if err != nil {
		return err
	}
	argPtr, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verbPtr, targetPtr, argPtr, cwdPtr, windows.SW_SHOWNORMAL)
}

// TerminatePID はハンドルを保持した状態で生成時刻(CreateTime)を厳密照合する（フェイルクローズ）。
// GetProcessTimes に失敗した場合も誤終了防止のため中止する。
func TerminatePID(pid int32, expectedCreateTime int64) error {
	access := uint32(windows.PROCESS_TERMINATE)
	if expectedCreateTime > 0 {
		access |= windows.PROCESS_QUERY_LIMITED_INFORMATION
	}
	h, err := windows.OpenProcess(access, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrAccessDenied
		}
		return err
	}
	defer windows.CloseHandle(h)

	if expectedCreateTime > 0 {
		var creation, exit, kernel, user windows.Filetime
		if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				return ErrAccessDenied
			}
			return ErrCreateTimeVerify
		}
		actual := int64(creation.HighDateTime)<<32 | int64(creation.LowDateTime)
		if actual != expectedCreateTime {
			return ErrProcessRecycled
		}
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrAccessDenied
		}
		return err
	}
	return nil
}

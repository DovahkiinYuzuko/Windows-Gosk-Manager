//go:build !windows

package sys

import "errors"

var (
	ErrAccessDenied     = errors.New("access denied")
	ErrProcessRecycled  = errors.New("process already exited or pid recycled")
	ErrCreateTimeVerify = errors.New("could not verify process creation time")
)

func IsElevated() bool           { return false }
func EnableDebugPrivilege() bool { return false }
func RelaunchAsAdmin() error     { return errors.New("windows only") }
func TerminatePID(int32, int64) error {
	return errors.New("windows only")
}

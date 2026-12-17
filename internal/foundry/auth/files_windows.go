package auth

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// privatePath checks the path type only. Access is restricted by the ACL that
// secureDir places on the sessions directory, which files inherit.
func privatePath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() != directory || info.Mode()&os.ModeSymlink != 0 || (!directory && !info.Mode().IsRegular()) {
		return errors.New("expected a regular file or directory, without symlinks")
	}
	return nil
}

// secureDir restricts the sessions directory to the current user and SYSTEM.
// The ACL is protected from inheritance and is inherited by the session files.
func secureDir(dir string) error {
	if err := privatePath(dir, true); err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// replaceFile swaps the session file atomically. Another conductor deployments process can hold
// the target open for a few milliseconds while reading, so sharing violations
// are retried briefly.
func replaceFile(from, to string) error {
	source, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		err = windows.MoveFileEx(source, target, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		busy := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
		if !busy || attempt == 20 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

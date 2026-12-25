//go:build windows

package attachments

import (
	"os"

	"golang.org/x/sys/windows"
)

func verifyPrivateDir(root string) error {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrUnavailable
	}
	ptr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return ErrUnavailable
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return ErrUnavailable
	}
	sd, err := windows.GetNamedSecurityInfo(root, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return ErrUnavailable
	}
	ownerSID, _, err := sd.Owner()
	if err != nil || ownerSID == nil {
		return ErrUnavailable
	}
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tokenUser == nil || tokenUser.User.Sid == nil {
		return ErrUnavailable
	}
	if !ownerSID.Equals(tokenUser.User.Sid) {
		return ErrUnavailable
	}
	return nil
}

func openPrivateFileReadOnly(path string) (*os.File, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	// Open without following reparse points (symlinks/junctions) so the handle
	// itself can be inspected atomically before any bytes are read.
	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, ErrUnavailable
	}
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil ||
		fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		_ = windows.CloseHandle(h)
		return nil, ErrUnavailable
	}
	return os.NewFile(uintptr(h), path), nil
}

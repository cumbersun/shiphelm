//go:build windows

package skillcache

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

func acquireCacheLock(ctx context.Context, path string) (func(), error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Open without following reparse points (symlinks/junctions).
	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, err
	}
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil ||
		fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		_ = windows.CloseHandle(h)
		return nil, errors.New("unsafe skill cache lock file")
	}
	for {
		var ov windows.Overlapped
		err = windows.LockFileEx(
			h,
			windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
			0,
			1,
			0,
			&ov,
		)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			_ = windows.CloseHandle(h)
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = windows.CloseHandle(h)
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return func() {
		var ov windows.Overlapped
		_ = windows.UnlockFileEx(h, 0, 1, 0, &ov)
		_ = windows.CloseHandle(h)
	}, nil
}

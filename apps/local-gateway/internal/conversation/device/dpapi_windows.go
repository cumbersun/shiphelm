//go:build windows

package device

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const cryptProtectUIForbidden = 0x1

var (
	crypt32DLL             = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData   = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32DLL.NewProc("CryptUnprotectData")
)

type dataBlob struct {
	Size uint32
	Data *byte
}

func newDataBlob(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{
		Size: uint32(len(b)),
		Data: &b[0],
	}
}

func (b *dataBlob) bytes() []byte {
	if b.Size == 0 || b.Data == nil {
		return nil
	}
	src := unsafe.Slice(b.Data, b.Size)
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

func dpapiProtect(plaintext, entropy []byte) ([]byte, error) {
	inBlob := newDataBlob(plaintext)
	entropyBlob := newDataBlob(entropy)
	var outBlob dataBlob
	r1, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(inBlob)),
		0,
		uintptr(unsafe.Pointer(entropyBlob)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 {
		return nil, err
	}
	defer func() {
		if outBlob.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	return outBlob.bytes(), nil
}

func dpapiUnprotect(ciphertext, entropy []byte) ([]byte, error) {
	inBlob := newDataBlob(ciphertext)
	entropyBlob := newDataBlob(entropy)
	var outBlob dataBlob
	r1, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(inBlob)),
		0,
		uintptr(unsafe.Pointer(entropyBlob)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 {
		return nil, err
	}
	defer func() {
		if outBlob.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
		}
	}()
	return outBlob.bytes(), nil
}

func verifyWindowsCredentialPath(path string) error {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return errors.New("受保护凭据路径无效")
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("受保护凭据路径不安全")
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return errors.New("无法验证受保护凭据属主")
	}
	ownerSID, _, err := sd.Owner()
	if err != nil || ownerSID == nil {
		return errors.New("无法读取受保护凭据属主")
	}
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tokenUser == nil || tokenUser.User.Sid == nil || !ownerSID.Equals(tokenUser.User.Sid) {
		return errors.New("受保护凭据属主不匹配")
	}
	return nil
}

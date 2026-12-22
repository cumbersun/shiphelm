package logic

import (
	"errors"
	"testing"
)

func TestProjectMaterialMaxUploadBytesIs50MB(t *testing.T) {
	t.Parallel()

	if got, want := ProjectMaterialMaxUploadBytes(), int64(50<<20); got != want {
		t.Fatalf("ProjectMaterialMaxUploadBytes() = %d, want %d", got, want)
	}
}

func TestResolveMaterialContentTypeArchiveAndMovFallback(t *testing.T) {
	t.Parallel()

	cases := []struct {
		declared string
		fileName string
		want     string
	}{
		{"", "bug.zip", "application/zip"},
		{"application/octet-stream", "bug.ZIP", "application/zip"},
		{"", "bug.rar", "application/vnd.rar"},
		{"application/x-rar", "bug.rar", "application/vnd.rar"},
		{"application/x-rar-compressed", "bug.rar", "application/vnd.rar"},
		{"application/x-zip-compressed", "bug.zip", "application/zip"},
		{"application/octet-stream", "bug.7z", "application/x-7z-compressed"},
		{"", "screen.mov", "video/quicktime"},
		{"video/quicktime", "screen.mov", "video/quicktime"},
	}
	for _, tc := range cases {
		if got := resolveMaterialContentType(tc.declared, tc.fileName); got != tc.want {
			t.Errorf("resolveMaterialContentType(%q, %q) = %q, want %q", tc.declared, tc.fileName, got, tc.want)
		}
	}
}

func TestValidateMaterialMimeConsistencyArchives(t *testing.T) {
	t.Parallel()

	zipMagic := []byte{0x50, 0x4B, 0x03, 0x04, 0x14, 0x00, 0x00, 0x00, 0x08, 0x00}
	rarMagic := []byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00, 0x00, 0x00}
	sevenZipMagic := []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C, 0x00, 0x04, 0x00, 0x00}
	movMagic := append([]byte{0x00, 0x00, 0x00, 0x14}, []byte("ftypqt  ")...)
	phpScript := []byte("<?php echo 'hi'; ?>")

	cases := []struct {
		name     string
		declared string
		body     []byte
		wantErr  bool
	}{
		{"zip declared as application/zip", "application/zip", zipMagic, false},
		{"zip declared as x-zip-compressed", "application/x-zip-compressed", zipMagic, false},
		{"rar passes as binary", "application/vnd.rar", rarMagic, false},
		{"7z passes as binary", "application/x-7z-compressed", sevenZipMagic, false},
		{"mov passes as video", "video/quicktime", movMagic, false},
		{"php disguised as zip rejected", "application/zip", phpScript, true},
		{"php disguised as image rejected", "image/jpeg", phpScript, true},
	}
	for _, tc := range cases {
		err := validateMaterialMimeConsistency(tc.declared, tc.body)
		if tc.wantErr && !errors.Is(err, ErrProjectMaterialMimeNotAllowed) {
			t.Errorf("%s: expected ErrProjectMaterialMimeNotAllowed, got %v", tc.name, err)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		}
	}
}

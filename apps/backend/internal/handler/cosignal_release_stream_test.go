package handler

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type brokenReleaseReader struct{}

func (brokenReleaseReader) Read(p []byte) (int, error) { return copy(p, "abc"), io.ErrUnexpectedEOF }

type brokenReleaseWriter struct{}

func (brokenReleaseWriter) Write(p []byte) (int, error) { return 1, io.ErrClosedPipe }

func TestCosignalReleaseStreamDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name     string
		source   io.Reader
		dest     io.Writer
		expected int64
		side     string
		want     error
	}{
		{"complete", bytes.NewBufferString("abc"), &bytes.Buffer{}, 3, "", nil},
		{"upstream truncated", brokenReleaseReader{}, &bytes.Buffer{}, 3, "upstream_read", io.ErrUnexpectedEOF},
		{"downstream disconnected", bytes.NewBufferString("abc"), brokenReleaseWriter{}, 1, "downstream_write", io.ErrClosedPipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, side, err := copyCosignalReleaseStream(tc.dest, tc.source)
			if n != tc.expected || side != tc.side || !errors.Is(err, tc.want) {
				t.Fatalf("bytes=%d side=%s err=%v", n, side, err)
			}
		})
	}
}

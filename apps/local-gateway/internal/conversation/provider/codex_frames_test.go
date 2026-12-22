package provider

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

func TestCodexFrameReaderBoundaries(t *testing.T) {
	for _, size := range []int{0, 64 << 10, maxCodexFrameBytes - 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			frame := strings.Repeat("x", size) + "\n"
			r := newCodexFrameReader(strings.NewReader(frame + "tail"))
			if !r.Scan() || string(r.Bytes()) != frame {
				t.Fatalf("frame not preserved: size=%d, err=%v", size, r.Err())
			}
			if !r.Scan() || string(r.Bytes()) != "tail" {
				t.Fatalf("final frame without newline lost: %v", r.Err())
			}
			if r.Scan() || r.Err() != nil {
				t.Fatalf("unexpected result after EOF: %v", r.Err())
			}
		})
	}
}

func TestCodexFrameReaderReadError(t *testing.T) {
	want := errors.New("broken pipe")
	r := newCodexFrameReader(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(want)))
	if r.Scan() || !errors.Is(r.Err(), want) {
		t.Fatalf("partial frame must not hide read error: %v", r.Err())
	}
}

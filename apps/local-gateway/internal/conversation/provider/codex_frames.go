package provider

import (
	"bufio"
	"errors"
	"fmt"
	"io"
)

// Protocol frames may contain complete tool output or file diffs. Their bound
// is independent of the much smaller normalized events sent to the browser.
const maxCodexFrameBytes = 32 << 20

type codexFrameReader struct {
	reader *bufio.Reader
	data   []byte
	err    error
}

func newCodexFrameReader(reader io.Reader) *codexFrameReader {
	return &codexFrameReader{reader: bufio.NewReaderSize(reader, 64<<10)}
}

func (r *codexFrameReader) Scan() bool {
	if r.err != nil {
		return false
	}
	// Do not retain a large frame's capacity for the remainder of the run.
	r.data = nil
	for {
		part, err := r.reader.ReadSlice('\n')
		if len(part) > maxCodexFrameBytes-len(r.data) {
			r.data = nil
			r.err = fmt.Errorf("Codex protocol message exceeds 32 MiB limit")
			return false // Never skip or partially interpret an oversized frame.
		}
		r.data = append(r.data, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		r.err = err
		return err == nil || (errors.Is(err, io.EOF) && len(r.data) > 0)
	}
}

func (r *codexFrameReader) Bytes() []byte { return r.data }
func (r *codexFrameReader) Err() error {
	if errors.Is(r.err, io.EOF) {
		return nil
	}
	return r.err
}

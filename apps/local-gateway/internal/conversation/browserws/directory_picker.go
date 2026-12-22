package browserws

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
)

// The native dialog only returns a selection. The existing bind endpoint remains
// the explicit confirmation boundary; choosing or cancelling does not save it.
func (h *Files) chooseDirectory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	// Drain the small request before opening the dialog so net/http can observe
	// browser disconnects and cancel the native process while it is waiting.
	if _, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 1024)); err != nil {
		localError(w, 400, "invalid_payload")
		return
	}
	if !h.pickingDirectory.CompareAndSwap(false, true) {
		localError(w, 409, "directory_picker_busy")
		return
	}
	defer h.pickingDirectory.Store(false)
	path, err := h.pickDirectory(r.Context())
	if err != nil {
		localError(w, 503, "directory_picker_unavailable")
		return
	}
	localReply(w, 200, map[string]any{"path": path, "cancelled": path == ""})
}

func nativeDirectoryPicker(ctx context.Context) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("native directory picker requires macOS")
	}
	// No request data is interpolated into the script. Cancellation is handled by
	// error number, independent of the user's system language.
	const script = `try
    activate
    set selectedFolder to choose folder with prompt "选择工作目录"
    return POSIX path of selectedFolder
on error number -128
    return ""
end try`
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script).Output()
	if err != nil {
		return "", err
	}
	// Remove only osascript's line terminator; spaces in a path are meaningful.
	return strings.TrimSuffix(string(out), "\n"), nil
}

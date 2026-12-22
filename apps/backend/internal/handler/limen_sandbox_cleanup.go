package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/limenproxy"
	"gateai_aicp/apps/backend/internal/pkg/limensandbox"
)

// sandboxRunCleanup snapshots only explicit expert run requests. Do not infer
// identity from thread metadata or close Pods on history/uploads/files requests.
// Keep proxy bytes unchanged, including attachments and unknown protocol fields.
func sandboxRunCleanup(r *http.Request, baseURL string) func() {
	noop := func() {}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, limenproxy.PathPrefix), "/"), "/")
	if baseURL == "" || r.Method != http.MethodPost || len(parts) != 4 || parts[0] != "threads" || parts[2] != "runs" || (parts[3] != "stream" && parts[3] != "wait") || r.Body == nil {
		return noop
	}
	original := r.Body
	raw, err := io.ReadAll(original)
	r.Body = &restoredRunBody{Reader: io.MultiReader(bytes.NewReader(raw), original), Closer: original}
	if err != nil {
		return noop
	}
	var body struct {
		Config struct {
			Configurable struct {
				Experts []string `json:"expert_mode"`
			} `json:"configurable"`
		} `json:"config"`
	}
	if json.Unmarshal(raw, &body) != nil || len(body.Config.Configurable.Experts) != 1 {
		return noop
	}
	expert := body.Config.Configurable.Experts[0]
	if !limensandbox.Eligible(expert) {
		return noop
	}
	session := limensandbox.Session{AccountID: r.Header.Get("X-Gate-Account-Id"), UserID: r.Header.Get("X-Gate-User-Id"), ThreadID: parts[1]}
	// Call only after ReverseProxy has finished consuming/transmitting the stream.
	// Browser disconnect does not stop a remote run (on_disconnect=continue), so
	// Release always uses force=false and leaves in-flight sessions to the reaper.
	return func() { limensandbox.ReleaseAndLog(r.Context(), baseURL, expert, session) }
}

type restoredRunBody struct {
	io.Reader
	io.Closer
}

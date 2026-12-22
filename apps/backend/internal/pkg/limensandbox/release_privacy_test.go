package limensandbox

import (
	"bytes"
	"context"
	"fmt"
	"github.com/zeromicro/go-zero/core/logx"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReleaseLogsOnlyTrustedCleanupCoordinates(t *testing.T) {
	const marker = "synthetic-private-signature-and-user@example.invalid"
	var output bytes.Buffer
	old := logx.Reset()
	logx.SetWriter(logx.NewWriter(&output))
	defer logx.SetWriter(old)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"data":{"status":%q,"reason":%q}}`, marker, "https://private.invalid/?signature="+marker)
	}))
	defer server.Close()
	if err := Release(context.Background(), server.URL, "codrive_abee", Session{UserID: "fixture", ThreadID: "thread-coordinate"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), marker) {
		t.Fatal("untrusted sandbox response leaked into cleanup log")
	}
	if !strings.Contains(output.String(), "thread-coordinate") || !strings.Contains(output.String(), "codrive_abee") {
		t.Fatal("stable cleanup coordinates missing")
	}
}

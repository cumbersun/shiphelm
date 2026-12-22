package types

import (
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArtifactLinkRequestHTTPParsing(t *testing.T) {
	for _, body := range []string{
		`{"artifact_type":"FINAL","title":"1","url":"https://example.com/document"}`,
		`{"work_item_id":"work-1","artifact_type":"FINAL","title":"1","url":"https://example.com/document"}`,
		`{"node_id":"node-1","work_item_id":"work-1","artifact_type":"FINAL","url":"https://example.com/document"}`,
	} {
		t.Run(body, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/artifacts/links", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			var input CreateRequirementArtifactLinkRequest
			if err := httpx.ParseJsonBody(request, &input); err != nil {
				t.Fatalf("valid link request rejected by HTTP parser: %v", err)
			}
			if input.ArtifactType != "FINAL" || input.URL != "https://example.com/document" {
				t.Fatalf("request values lost: %#v", input)
			}
		})
	}
}

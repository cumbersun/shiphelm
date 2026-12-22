package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImageFileRefRoundTrip(t *testing.T) {
	ref := ImageRef{ID: strings.Repeat("a", 64), GatewayID: "g", Name: "a.png", MIMEType: "image/png", SizeBytes: 123}
	payload := RunDispatchPayload{FileRefs: []FileRef{{Image: &ref}}}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var decoded RunDispatchPayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.FileRefs) != 1 || decoded.FileRefs[0].Image == nil || *decoded.FileRefs[0].Image != ref || decoded.FileRefs[0].Image.Validate() != nil {
		t.Fatal("image reference did not round trip")
	}
	ref.MIMEType = "image/svg+xml"
	if ref.Validate() == nil {
		t.Fatal("SVG accepted")
	}
	ref.MIMEType = "image/png"
	ref.SizeBytes = MaxImageBytes + 1
	if ref.Validate() == nil {
		t.Fatal("oversize accepted")
	}
	var legacy RunDispatchPayload
	if json.Unmarshal([]byte(`{"file_refs":[{"workspace_ref":"w","path":"a.md"}]}`), &legacy) != nil || legacy.FileRefs[0].Image != nil {
		t.Fatal("legacy ref changed")
	}
}

package browserws

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/attachments"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestImageAttachmentHTTPContract(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	images, err := attachments.New(t.TempDir(), "u", "g")
	if err != nil {
		t.Fatal(err)
	}
	h := NewFiles(db, []string{"http://localhost:5173"}, t.TempDir())
	h.Images = images
	var body bytes.Buffer
	png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	call := func(route, origin, gateway string, content []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/execution/v1"+route, bytes.NewReader(content))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Gateway-ID", gateway)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("/attachments/images", "https://evil.example", "g", body.Bytes()); rec.Code != 403 {
		t.Fatal("foreign origin accepted")
	}
	if rec := call("/attachments/images", "http://localhost:5173", "wrong", body.Bytes()); rec.Code != 403 {
		t.Fatal("wrong binding accepted")
	}
	rec := call("/attachments/images", "http://localhost:5173", "g", body.Bytes())
	if rec.Code != 201 {
		t.Fatal(rec.Code, rec.Body)
	}
	var response struct{ Data protocol.ImageRef }
	if json.Unmarshal(rec.Body.Bytes(), &response) != nil {
		t.Fatal("invalid response")
	}
	ref, _ := json.Marshal(response.Data)
	content := call("/attachments/images/content", "http://localhost:5173", "g", ref)
	if content.Code != 200 || !bytes.Equal(content.Body.Bytes(), body.Bytes()) || content.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("read contract failed")
	}
	response.Data.ID = "../../private"
	bad, _ := json.Marshal(response.Data)
	if rec := call("/attachments/images/content", "http://localhost:5173", "g", bad); rec.Code != 404 {
		t.Fatal("arbitrary path accepted")
	}
}

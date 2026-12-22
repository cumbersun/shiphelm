package handler

import (
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestImportVibeShareTopicsFileHandlerAcceptsJSONFile(t *testing.T) {
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "vibecoding.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("{\"topics\":[],\"deletedTopicIds\":[],\"periodTopicOrder\":{}}")); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("spaceId", "not-a-uuid"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("source", "vibecoding-json"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("mode", "dry_run"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/vibe-share/topics:import-file", strings.NewReader(body.String()))
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	ImportVibeShareTopicsFileHandler(&svc.ServiceContext{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "spaceId is invalid") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestImportVibeShareTopicsFileHandlerRejectsInvalidJSON(t *testing.T) {
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "broken.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("{\"topics\":"))
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/vibe-share/topics:import-file", strings.NewReader(body.String()))
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	ImportVibeShareTopicsFileHandler(&svc.ServiceContext{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

package larkabee

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

type recordingImageUploader struct {
	users []string
	files []UploadFile
	err   error
}

func (u *recordingImageUploader) UploadImage(_ context.Context, user string, file UploadFile) (string, error) {
	u.users = append(u.users, user)
	u.files = append(u.files, file)
	if u.err != nil {
		return "", u.err
	}
	return "https://images.example/" + file.Name, nil
}

type imageUploadAsker struct {
	stubAsker
	uploadErr error
}

func (a *imageUploadAsker) UploadFiles(_ context.Context, _ AskInput, files []UploadFile) ([]map[string]any, error) {
	if a.uploadErr != nil {
		return nil, a.uploadErr
	}
	var result []map[string]any
	for _, file := range files {
		result = append(result, map[string]any{"filename": file.Name, "file_id": "sandbox-" + file.Name})
	}
	return result, nil
}
func TestServiceUploadsImagesAsBytesAndProvidesPlatformURLs(t *testing.T) {
	asker := &imageUploadAsker{}
	uploader := &recordingImageUploader{}
	service := NewService(asker, ServiceConfig{ImageUploader: uploader})
	_, err := service.ReplyFor(context.Background(), Message{Content: "创建 Bug", UserID: "mapped-user", Files: []UploadFile{{Name: "shot.png", Data: pngBytes}, {Name: "notes.txt", Data: []byte("notes")}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(uploader.files) != 1 || uploader.users[0] != "mapped-user" || string(uploader.files[0].Data) != string(pngBytes) {
		t.Fatalf("image upload identity/bytes: %+v", uploader)
	}
	prompt := asker.input.Prompt
	if !strings.Contains(prompt, `<attachments>[{"filename":"shot.png","platform_url":"https://images.example/shot.png"}]</attachments>`) {
		t.Fatalf("missing platform URL: %s", prompt)
	}
	if strings.Contains(prompt, base64.StdEncoding.EncodeToString(pngBytes)) || strings.Contains(prompt, "data:image") {
		t.Fatal("image bytes entered model prompt")
	}
	if len(asker.input.Files) != 2 {
		t.Fatalf("sandbox files lost: %+v", asker.input.Files)
	}
}
func TestServiceImageUploadFailureIsExplicitWithoutLosingTextOrSandbox(t *testing.T) {
	asker := &imageUploadAsker{}
	uploader := &recordingImageUploader{err: errors.New("private storage error")}
	service := NewService(asker, ServiceConfig{ImageUploader: uploader})
	_, err := service.ReplyFor(context.Background(), Message{Content: "分析截图", UserID: "user", Files: []UploadFile{{Name: "shot.png", Data: pngBytes}}})
	if err != nil {
		t.Fatal(err)
	}
	prompt := asker.input.Prompt
	if !strings.Contains(prompt, "图片未能生成平台链接") || !strings.Contains(prompt, "不要读取或传递图片的 base64") {
		t.Fatalf("missing actionable failure: %s", prompt)
	}
	if strings.Contains(prompt, "private storage error") || strings.Contains(prompt, "<attachments>") {
		t.Fatal("leaked internals or invented URL")
	}
	if len(asker.input.Files) != 1 {
		t.Fatal("sandbox image lost")
	}
}
func TestServicePlatformImageAvailableWhenSandboxFails(t *testing.T) {
	asker := &imageUploadAsker{uploadErr: errors.New("sandbox down")}
	uploader := &recordingImageUploader{}
	service := NewService(asker, ServiceConfig{ImageUploader: uploader})
	_, err := service.ReplyFor(context.Background(), Message{Content: "创建 Bug", UserID: "user", Files: []UploadFile{{Name: "shot.png", Data: pngBytes}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asker.input.Prompt, "https://images.example/shot.png") {
		t.Fatal("platform URL lost with sandbox failure")
	}
}

func TestServiceImageOnlyMessageGetsPlatformURL(t *testing.T) {
	asker := &imageUploadAsker{}
	_, err := NewService(asker, ServiceConfig{ImageUploader: &recordingImageUploader{}}).ReplyFor(context.Background(), Message{UserID: "user", Files: []UploadFile{{Name: "shot.png", Data: pngBytes}}})
	if err != nil || !strings.Contains(asker.input.Prompt, "https://images.example/shot.png") {
		t.Fatalf("image-only message: %v", err)
	}
}

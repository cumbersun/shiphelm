package larkabee

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// 事件里的 post 正文是顶层裸结构（没有 zh_cn 包装），这是 2026-09-18 群里实测抓到的形状。
const eventPostContent = `{"title":"","content":[[{"tag":"img","image_key":"img_v3_abc"}],[{"tag":"at","user_id":"ou_bot","user_name":"Abee"},{"tag":"text","text":" 你能看图片信息不? 顺便问 "},{"tag":"at","user_id":"ou_rock","user_name":"Rock"},{"tag":"a","text":"这个链接","href":"https://example.com/x"}]]}`

// at 标签用哪种 id 形态不由我们决定；只认 open_id 会把「@Abee」漏在正文里，
// 所以名字也要能兜住（两者都来自事件 mentions 里 IsBot 的那条）。
func TestParsePostContentStripsBotMentionByNameWhenIDFormDiffers(t *testing.T) {
	raw := `{"content":[[{"tag":"at","user_id":"on_union_form","user_name":"Abee"},{"tag":"text","text":" 在吗"}]]}`
	if got := parsePostContent(raw, map[string]struct{}{"ou_bot": {}, "Abee": {}}); got.Text != "在吗" {
		t.Fatalf("text = %q, want the bot mention stripped", got.Text)
	}
	// 同名的人类成员不会被误剥：机器人集合里没有他的任何标识。
	raw2 := `{"content":[[{"tag":"at","user_id":"ou_rock","user_name":"Rock"},{"tag":"text","text":" 看下"}]]}`
	if got := parsePostContent(raw2, map[string]struct{}{"ou_bot": {}, "Abee": {}}); got.Text != "@Rock 看下" {
		t.Fatalf("text = %q, want the human mention kept", got.Text)
	}
}

func TestParsePostContentEventShape(t *testing.T) {
	got := parsePostContent(eventPostContent, map[string]struct{}{"ou_bot": {}})
	if got.Text != "你能看图片信息不? 顺便问 @Rock这个链接(https://example.com/x)" {
		t.Fatalf("text = %q", got.Text)
	}
	if len(got.Attachments) != 1 || got.Attachments[0].Type != "image" || got.Attachments[0].Key != "img_v3_abc" {
		t.Fatalf("attachments = %+v", got.Attachments)
	}
}

func TestParsePostContentApiShapeAndMedia(t *testing.T) {
	raw := `{"zh_cn":{"title":"周报","content":[[{"tag":"text","text":"见附件"}],[{"tag":"media","file_key":"file_v3_x","file_name":"report.xlsx"}]]}}`
	got := parsePostContent(raw, nil)
	if got.Text != "周报\n见附件" {
		t.Fatalf("text = %q", got.Text)
	}
	if len(got.Attachments) != 1 || got.Attachments[0] != (LarkAttachment{Type: "file", Key: "file_v3_x", Name: "report.xlsx"}) {
		t.Fatalf("attachments = %+v", got.Attachments)
	}
	if p := parsePostContent("not json", nil); p.Text != "" || len(p.Attachments) != 0 {
		t.Fatalf("garbage must parse to empty: %+v", p)
	}
}

func TestParseSingleAttachment(t *testing.T) {
	if got := parseSingleAttachment("image", `{"image_key":"img_1"}`); len(got) != 1 || got[0].Key != "img_1" || got[0].Type != "image" {
		t.Fatalf("image = %+v", got)
	}
	if got := parseSingleAttachment("file", `{"file_key":"file_1","file_name":"a.csv"}`); len(got) != 1 || got[0].Name != "a.csv" {
		t.Fatalf("file = %+v", got)
	}
	if got := parseSingleAttachment("text", `{"text":"hi"}`); got != nil {
		t.Fatalf("text must not yield attachment: %+v", got)
	}
}

func TestExtractLarkMessageAttachmentsFromHistory(t *testing.T) {
	post := `{"zh_cn":{"title":"资料","content":[[{"tag":"media","file_key":"file_v3_pdf","file_name":"计划.pdf"}]]}}`
	got := ExtractLarkMessageAttachments("post", post)
	if len(got) != 1 || got[0].Type != "file" || got[0].Key != "file_v3_pdf" || got[0].Name != "计划.pdf" {
		t.Fatalf("post attachments=%+v", got)
	}
	got = ExtractLarkMessageAttachments("image", `{"image_key":"img_v3_abc"}`)
	if len(got) != 1 || got[0].Type != "image" || got[0].Key != "img_v3_abc" {
		t.Fatalf("image attachments=%+v", got)
	}
	got = ExtractLarkMessageAttachments("audio", `{"file_key":"file_v3_audio"}`)
	if len(got) != 0 {
		t.Fatalf("raw audio must not be passed to Limen: %+v", got)
	}
	if !LarkMessageHasTranscript("audio", `{"transcript":"会议在下午三点"}`) || LarkMessageHasTranscript("audio", `{"file_key":"file_v3_audio"}`) {
		t.Fatal("audio transcript detection did not distinguish text from raw audio")
	}
}

func receiveEventPost(content string) *larkim.P2MessageReceiveV1 {
	msg := larkim.NewEventMessageBuilder().MessageId("om_post").ChatId("oc_1").ChatType("group").MessageType("post").Content(content).Build()
	return &larkim.P2MessageReceiveV1{Event: &larkim.P2MessageReceiveV1Data{Message: msg}}
}

// receiveEventPostWithParent 是「回复某条消息，同时自己也带富文本附件」的事件。
func receiveEventPostWithParent(content, parentID string) *larkim.P2MessageReceiveV1 {
	msg := larkim.NewEventMessageBuilder().MessageId("om_post").ChatId("oc_1").ChatType("group").
		MessageType("post").Content(content).ParentId(parentID).Build()
	return &larkim.P2MessageReceiveV1{Event: &larkim.P2MessageReceiveV1Data{Message: msg}}
}

type fakeResourceLookup struct {
	files map[string]UploadFile
}

func (f *fakeResourceLookup) GetMessageResource(_ context.Context, _ string, a LarkAttachment) (UploadFile, error) {
	if file, ok := f.files[a.Key]; ok {
		return file, nil
	}
	return UploadFile{}, errors.New("not found")
}

type uploadingAsker struct {
	uploaded []UploadFile
	input    AskInput
}

func (u *uploadingAsker) Ask(_ context.Context, input AskInput) (string, error) {
	u.input = input
	return "ok", nil
}

func (u *uploadingAsker) UploadFiles(_ context.Context, _ AskInput, files []UploadFile) ([]map[string]any, error) {
	u.uploaded = files
	out := make([]map[string]any, 0, len(files))
	for i, f := range files {
		out = append(out, map[string]any{"file_id": fmt.Sprintf("f%d", i), "filename": f.Name, "extension": ".png", "is_current_turn_upload": true})
	}
	return out, nil
}

func TestWorkerPostMessageWithImageReachesAbeeAsUploadedFile(t *testing.T) {
	asker := &uploadingAsker{}
	worker := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), &mappingResolver{byOpenID: map[string]UserIdentity{
		"ou_jory": {UserID: "user-jory", UserName: "Jory", UserKey: "jory-ai"},
	}})
	worker.WithResourceLookup(&fakeResourceLookup{files: map[string]UploadFile{"img_v3_abc": {Name: "shot.png", Data: []byte("png-bytes")}}})

	msg := &channeltypes.NormalizedMessage{
		MessageID: "om_post", ChatID: "oc_1", ChatType: "group", UserID: "ou_jory",
		RawContentType: "post", Content: "[rich text message]",
		Mentions: []channeltypes.Mention{{Key: "@_user_1", Name: "Abee", OpenID: "ou_bot", IsBot: true}},
		RawEvent: receiveEventPost(eventPostContent),
	}
	reply, err := worker.replyFor(context.Background(), msg, "k", nil)
	if err != nil || reply != "ok" {
		t.Fatalf("replyFor() = %q, %v", reply, err)
	}
	if len(asker.uploaded) != 1 || asker.uploaded[0].Name != "shot.png" {
		t.Fatalf("attachment not uploaded: %+v", asker.uploaded)
	}
	if len(asker.input.Files) != 1 || asker.input.Files[0]["file_id"] != "f0" {
		t.Fatalf("uploaded files not attached to run input: %+v", asker.input.Files)
	}
	prompt := asker.input.Prompt
	if strings.Contains(prompt, "[rich text message]") || !strings.Contains(prompt, "\n你能看图片信息不?") {
		t.Fatalf("post text not parsed into prompt: %q", prompt)
	}
	if !strings.Contains(prompt, `<uploaded_files>[{"filename":"shot.png","extension":".png"}]</uploaded_files>`) {
		t.Fatalf("uploaded_files block missing: %q", prompt)
	}
}

func TestWorkerReportsAttachmentDownloadFailure(t *testing.T) {
	asker := &uploadingAsker{}
	worker := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), &mappingResolver{byOpenID: map[string]UserIdentity{
		"ou_jory": {UserID: "user-jory", UserKey: "jory-ai"},
	}})
	worker.WithResourceLookup(&fakeResourceLookup{})
	msg := &channeltypes.NormalizedMessage{
		MessageID: "om_post", ChatID: "oc_1", ChatType: "group", UserID: "ou_jory",
		RawContentType: "post", RawEvent: receiveEventPost(eventPostContent),
	}
	if _, err := worker.replyFor(context.Background(), msg, "k", nil); err != nil {
		t.Fatal(err)
	}
	if len(asker.uploaded) != 0 || !strings.Contains(asker.input.Prompt, `"attachments_failed":1`) {
		t.Fatalf("download failure must be surfaced in context: uploaded=%d prompt=%q", len(asker.uploaded), asker.input.Prompt)
	}
}

func TestServerClientUploadsMultipartAndAttachesFilesToRun(t *testing.T) {
	var runBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/limen/api/v1/uploads":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("multipart parse: %v", err)
			}
			parts := r.MultipartForm.File["files"]
			if len(parts) != 1 || parts[0].Filename != "shot.png" {
				t.Fatalf("unexpected multipart files: %+v", parts)
			}
			f, _ := parts[0].Open()
			data, _ := io.ReadAll(f)
			if string(data) != "png-bytes" {
				t.Fatalf("file bytes = %q", data)
			}
			if r.Header.Get("X-Limen-Codrive-Token") != "delegated" || r.Header.Get("X-Limen-Token") != "sk" {
				t.Fatalf("upload lacks identity headers: %v", r.Header)
			}
			writeJSON(t, w, map[string]any{"file_ids": []map[string]any{{"file_id": "fid-1", "filename": "shot.png", "extension": ".png", "is_current_turn_upload": true}}})
		case "/limen/api/v1/threads":
			writeJSON(t, w, map[string]any{"thread_id": "thread-1"})
		case "/limen/api/v1/threads/thread-1/runs/stream":
			decodeJSON(t, r, &runBody)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"看到了\"}]}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a", LimenToken: "sk"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	input := AskInput{Prompt: "看图", UserID: "u", SessionToken: "delegated"}
	files, err := client.UploadFiles(context.Background(), input, []UploadFile{{Name: "shot.png", Data: []byte("png-bytes")}})
	if err != nil || len(files) != 1 || files[0]["file_id"] != "fid-1" {
		t.Fatalf("UploadFiles() = %+v, %v", files, err)
	}
	input.Files = files
	if reply, err := client.Ask(context.Background(), input); err != nil || reply != "看到了" {
		t.Fatalf("Ask() = %q, %v", reply, err)
	}
	in, _ := runBody["input"].(map[string]any)
	msgs, _ := in["messages"].([]any)
	human, _ := msgs[0].(map[string]any)
	kwargs, _ := human["additional_kwargs"].(map[string]any)
	attached, _ := kwargs["files"].([]any)
	if len(attached) != 1 {
		t.Fatalf("run input lacks additional_kwargs.files: %+v", human)
	}
}

// 群里**文件消息带不了 @**，所以「先发文件、再回复它 @Abee」是把文件交给 Abee 的唯一通路。
// 2026-09-19 实测：引用一份 PDF 提问，Abee 只拿到文件名，答「文件本身没有传到我可读取的范围」，
// 而它建议的「直接发给我」在群里根本做不到。引用里的附件必须真的取下来。
func TestQuotedFileIsDownloadedAndUploaded(t *testing.T) {
	asker := &uploadingAsker{}
	worker := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), &mappingResolver{byOpenID: map[string]UserIdentity{
		"ou_jory": {UserID: "user-jory", UserName: "Jory", UserKey: "jory-ai"},
	}})
	worker.WithMessageLookup(&fakeMessageLookup{messages: map[string]LarkMessage{
		"om_file": {SenderID: "ou_jory", SenderType: "user", MsgType: "file",
			Content: `{"file_key":"file_v3_pdf","file_name":"lark-pdf-acceptance.pdf"}`},
	}})
	worker.WithResourceLookup(&fakeResourceLookup{files: map[string]UploadFile{
		"file_v3_pdf": {Name: "lark-pdf-acceptance.pdf", Data: []byte("%PDF-1.3 fake")},
	}})

	msg := &channeltypes.NormalizedMessage{
		MessageID: "om_ask", ChatID: "oc_1", ChatType: "group", UserID: "ou_jory",
		Content:  "@_user_1 读一下我引用的这份 PDF",
		Mentions: []channeltypes.Mention{{Key: "@_user_1", Name: "Abee", OpenID: "ou_bot", IsBot: true}},
		RawEvent: receiveEventWithParent("om_file"),
	}
	if reply, err := worker.replyFor(context.Background(), msg, "k", nil); err != nil || reply != "ok" {
		t.Fatalf("replyFor() = %q, %v", reply, err)
	}
	if len(asker.uploaded) != 1 || asker.uploaded[0].Name != "lark-pdf-acceptance.pdf" {
		t.Fatalf("引用的文件没被取下来：%+v", asker.uploaded)
	}
	if len(asker.input.Files) != 1 {
		t.Fatalf("取下来了却没交给 Abee：%+v", asker.input.Files)
	}
	// 文件名同时还要留在引用文字里，模型才知道这一份就是用户指的那一份。
	if !strings.Contains(asker.input.Prompt, "lark-pdf-acceptance.pdf") {
		t.Fatalf("引用里没提到文件名：%q", asker.input.Prompt)
	}
}

// 本条消息自己带了附件时以本条为准，别把被引用的历史文件也一起重新灌进来。
func TestOwnAttachmentsWinOverQuotedOnes(t *testing.T) {
	asker := &uploadingAsker{}
	worker := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), &mappingResolver{byOpenID: map[string]UserIdentity{
		"ou_jory": {UserID: "user-jory", UserKey: "jory-ai"},
	}})
	worker.WithMessageLookup(&fakeMessageLookup{messages: map[string]LarkMessage{
		"om_file": {SenderID: "ou_jory", SenderType: "user", MsgType: "file",
			Content: `{"file_key":"file_v3_old","file_name":"历史文件.pdf"}`},
	}})
	worker.WithResourceLookup(&fakeResourceLookup{files: map[string]UploadFile{
		"img_v3_abc":  {Name: "shot.png", Data: []byte("png-bytes")},
		"file_v3_old": {Name: "历史文件.pdf", Data: []byte("%PDF old")},
	}})

	msg := &channeltypes.NormalizedMessage{
		MessageID: "om_ask", ChatID: "oc_1", ChatType: "group", UserID: "ou_jory",
		RawContentType: "post",
		Mentions:       []channeltypes.Mention{{Key: "@_user_1", Name: "Abee", OpenID: "ou_bot", IsBot: true}},
		RawEvent:       receiveEventPostWithParent(eventPostContent, "om_file"),
	}
	if reply, err := worker.replyFor(context.Background(), msg, "k", nil); err != nil || reply != "ok" {
		t.Fatalf("replyFor() = %q, %v", reply, err)
	}
	if len(asker.uploaded) != 1 || asker.uploaded[0].Name != "shot.png" {
		t.Fatalf("本条消息的附件应当优先且唯一：%+v", asker.uploaded)
	}
}

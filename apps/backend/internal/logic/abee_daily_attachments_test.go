package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type dailyAttachmentLookupFake struct {
	files map[string]larkabee.UploadFile
	err   error
}

func (f dailyAttachmentLookupFake) GetMessageResource(_ context.Context, _ string, attachment larkabee.LarkAttachment) (larkabee.UploadFile, error) {
	if f.err != nil {
		return larkabee.UploadFile{}, f.err
	}
	return f.files[attachment.Key], nil
}

func TestCollectAbeeDailyAttachmentsReadsSupportedFilesAndFailsClosed(t *testing.T) {
	var file larkopenapi.ChatMessage
	file.MessageID, file.MsgType = "om_file", "file"
	file.Body.Content = `{"file_key":"file_xlsx","file_name":"summary.xlsx"}`
	var audio larkopenapi.ChatMessage
	audio.MessageID, audio.MsgType = "om_audio", "audio"
	audio.Body.Content = `{"file_key":"audio_key"}`
	lookup := dailyAttachmentLookupFake{files: map[string]larkabee.UploadFile{"file_xlsx": {Name: "summary.xlsx", Data: []byte("xlsx")}}}
	got, warnings := CollectAbeeDailyAttachments(context.Background(), lookup, []larkopenapi.ChatMessage{file, audio})
	if len(got) != 1 || got[0].SourceMessageID != "om_file" || got[0].File.Name != "om_file_summary.xlsx" || string(got[0].File.Data) != "xlsx" {
		t.Fatalf("attachments=%+v", got)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings=%v", warnings)
	}
	got, warnings = CollectAbeeDailyAttachments(context.Background(), dailyAttachmentLookupFake{err: errors.New("permission denied secret")}, []larkopenapi.ChatMessage{file})
	if len(got) != 0 || len(warnings) != 1 || warnings[0] != "群消息附件未能读取" {
		t.Fatalf("failed resource must be redacted and fail closed: attachments=%+v warnings=%v", got, warnings)
	}
}

func TestCollectAbeeDailyAttachmentsHonorsPerMessageLimit(t *testing.T) {
	var post larkopenapi.ChatMessage
	post.MessageID, post.MsgType = "om_post", "post"
	post.Body.Content = `{"content":[[{"tag":"media","file_key":"1","file_name":"1.xlsx"},{"tag":"media","file_key":"2","file_name":"2.xlsx"},{"tag":"media","file_key":"3","file_name":"3.xlsx"},{"tag":"media","file_key":"4","file_name":"4.xlsx"},{"tag":"media","file_key":"5","file_name":"5.xlsx"},{"tag":"media","file_key":"6","file_name":"6.xlsx"}]]}`
	files := map[string]larkabee.UploadFile{}
	for i := 1; i <= 6; i++ {
		files[string(rune('0'+i))] = larkabee.UploadFile{Name: "file.xlsx", Data: []byte("x")}
	}
	got, warnings := CollectAbeeDailyAttachments(context.Background(), dailyAttachmentLookupFake{files: files}, []larkopenapi.ChatMessage{post})
	if len(got) != maxAbeeDailyAttachmentsPerMessage || len(warnings) != 1 {
		t.Fatalf("attachments=%d warnings=%v", len(got), warnings)
	}
}

func TestAbeeDailyPRDAttachmentScope(t *testing.T) {
	for _, name := range []string{"notes.pdf", "notes.docx", "notes.txt", "video.mp4"} {
		t.Run(name, func(t *testing.T) {
			m := larkopenapi.ChatMessage{MessageID: "om_file", MsgType: "file"}
			m.Body.Content = `{"file_key":"key","file_name":"` + name + `"}`
			// A failing lookup must never be reached for excluded formats.
			got, warnings := CollectAbeeDailyAttachments(context.Background(), dailyAttachmentLookupFake{err: errors.New("must not download")}, []larkopenapi.ChatMessage{m})
			if len(got) != 0 || len(warnings) != 0 {
				t.Fatalf("out-of-scope file should be silently excluded: got=%v warnings=%v", got, warnings)
			}
		})
	}
	for _, name := range []string{"notes.csv", "notes.XLSX", "notes.xls", "notes.html", "screenshot.PNG", "screenshot.jpg", "screenshot.jpeg", "screenshot.webp", "screenshot.gif"} {
		m := larkopenapi.ChatMessage{MessageID: "om_file", MsgType: "file"}
		m.Body.Content = `{"file_key":"key","file_name":"` + name + `"}`
		got, warnings := CollectAbeeDailyAttachments(context.Background(), dailyAttachmentLookupFake{files: map[string]larkabee.UploadFile{"key": {Name: name, Data: []byte("data")}}}, []larkopenapi.ChatMessage{m})
		if len(got) != 1 || len(warnings) != 0 {
			t.Fatalf("supported file %s was excluded: got=%v warnings=%v", name, got, warnings)
		}
	}
}

func TestAbeeDailyUnsupportedMessagesDoNotBecomeSummaryInput(t *testing.T) {
	audio := larkopenapi.ChatMessage{MessageID: "audio", MsgType: "audio"}
	audio.Body.Content = `{"text":"已完成","file_key":"audio"}`
	pdf := larkopenapi.ChatMessage{MessageID: "pdf", MsgType: "file"}
	pdf.Body.Content = `{"file_name":"notes.pdf","file_key":"pdf"}`
	text := larkopenapi.ChatMessage{MessageID: "text", MsgType: "text"}
	image := larkopenapi.ChatMessage{MessageID: "image", MsgType: "image"}
	got := excludeAbeeDailyUnsupportedMessages([]larkopenapi.ChatMessage{audio, pdf, text, image})
	if len(got) != 2 || got[0].MessageID != "text" || got[1].MessageID != "image" {
		t.Fatalf("must keep discussion/images but exclude unsupported media: %+v", got)
	}
}

func TestCollectAbeeDailyAttachmentsCapsWindowAtRunLimit(t *testing.T) {
	var messages []larkopenapi.ChatMessage
	files := map[string]larkabee.UploadFile{}
	for i := 0; i < maxAbeeEvidenceFilesPerRun+3; i++ {
		var m larkopenapi.ChatMessage
		m.MessageID, m.MsgType = fmt.Sprintf("om_%02d", i), "file"
		key := fmt.Sprintf("key_%02d", i)
		m.Body.Content = fmt.Sprintf(`{"file_key":%q,"file_name":"scope.csv"}`, key)
		files[key] = larkabee.UploadFile{Name: "scope.csv", Data: []byte(key)}
		messages = append(messages, m)
	}
	got, warnings := CollectAbeeDailyAttachments(context.Background(), dailyAttachmentLookupFake{files: files}, messages)
	if len(got) != maxAbeeEvidenceFilesPerRun || got[0].SourceMessageID != "om_00" || got[len(got)-1].SourceMessageID != fmt.Sprintf("om_%02d", maxAbeeEvidenceFilesPerRun-1) {
		t.Fatalf("window must keep the earliest %d attachments: got=%d", maxAbeeEvidenceFilesPerRun, len(got))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "附件超过") {
		t.Fatalf("omitted attachments must be disclosed once: %v", warnings)
	}
}

func TestCollectAbeeDailyAttachmentsTruncatesLongTextEvidenceWithoutWarning(t *testing.T) {
	message := func(id, key, name string) larkopenapi.ChatMessage {
		var m larkopenapi.ChatMessage
		m.MessageID, m.MsgType = id, "file"
		m.Body.Content = fmt.Sprintf(`{"file_key":%q,"file_name":%q}`, key, name)
		return m
	}
	row := "编号,事项,负责人甲\n" // 11 runes per row: 5000 is not a row boundary
	longCSV := strings.Repeat(row, 1000)
	longHTML := "<p>" + strings.Repeat("长", 7000) + "</p>"
	binary := append([]byte{0xff, 0xfe}, []byte(strings.Repeat("x", 9000))...)
	lookup := dailyAttachmentLookupFake{files: map[string]larkabee.UploadFile{
		"csv":   {Name: "long.csv", Data: []byte(longCSV)},
		"html":  {Name: "long.html", Data: []byte(longHTML)},
		"short": {Name: "short.csv", Data: []byte(row)},
		"xlsx":  {Name: "big.xlsx", Data: []byte(strings.Repeat("y", 9000))},
		"bad":   {Name: "bad.csv", Data: binary},
	}}
	got, warnings := CollectAbeeDailyAttachments(context.Background(), lookup, []larkopenapi.ChatMessage{
		message("om_1", "csv", "long.csv"), message("om_2", "html", "long.html"), message("om_3", "short", "short.csv"),
		message("om_4", "xlsx", "big.xlsx"), message("om_5", "bad", "bad.csv"),
	})
	// Truncation is disclosed inside the file; an input warning would block sending the whole report.
	if len(warnings) != 0 || len(got) != 5 {
		t.Fatalf("attachments=%d warnings=%v", len(got), warnings)
	}
	csvText := string(got[0].File.Data)
	body, marker, ok := strings.Cut(csvText, "\n\n【资料已截断")
	if !ok || !strings.Contains(marker, "原文共 11000 字") || !strings.Contains(marker, "以下内容未读取") {
		t.Fatalf("csv marker missing: %q", csvText[len(csvText)-120:])
	}
	if n := len([]rune(body)); n > maxAbeeDailyTextEvidenceRunes || n != 4994 || !strings.HasSuffix(body, "\n") {
		t.Fatalf("csv must keep whole rows within the limit, kept %d runes", n)
	}
	htmlBody, htmlMarker, ok := strings.Cut(string(got[1].File.Data), "\n\n【资料已截断")
	if !ok || len([]rune(htmlBody)) != maxAbeeDailyTextEvidenceRunes || !strings.Contains(htmlMarker, "原文共 7007 字") {
		t.Fatalf("html truncation wrong: kept=%d marker=%q", len([]rune(htmlBody)), htmlMarker)
	}
	if string(got[2].File.Data) != row || len(got[3].File.Data) != 9000 || len(got[4].File.Data) != len(binary) {
		t.Fatalf("short text, spreadsheets and non-UTF-8 data must stay unchanged")
	}
}

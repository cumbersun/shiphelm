package logic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestDailyOrdinaryMultiAttachmentIdentityReachesVerifiedReceipt(t *testing.T) {
	for _, kind := range []string{"images", "nameless_images", "same_filename"} {
		t.Run(kind, func(t *testing.T) {
			input := dailyFactsInput()
			input.Environment, input.LocalDate, input.GroupScope = "test", "2026-10-21", "unbound"
			m := input.Messages[0]
			m.MsgType = "post"
			m.Body.Content = `{"content":[[{"tag":"img","image_key":"one"},{"tag":"img","image_key":"two"}]]}`
			if kind == "same_filename" {
				m.Body.Content = `{"content":[[{"tag":"media","file_key":"one","file_name":"report.xlsx"},{"tag":"media","file_key":"two","file_name":"report.xlsx"}]]}`
			}
			lookup := dailyAttachmentLookupFake{files: map[string]larkabee.UploadFile{
				"one": {Name: "report.png", Data: []byte("first contents")},
				"two": {Name: "report.png", Data: []byte("different contents")},
			}}
			if kind == "nameless_images" {
				for key, file := range lookup.files {
					file.Name = ""
					lookup.files[key] = file
				}
			}
			files, warnings := CollectAbeeDailyAttachments(context.Background(), lookup, []larkopenapi.ChatMessage{m})
			if len(files) != 2 || len(warnings) != 0 {
				t.Fatalf("must preserve both original attachments: files=%d warnings=%v", len(files), warnings)
			}
			rows := []abeeOrdinaryResourceReceipt{}
			for _, f := range files {
				if f.SourceMessageID != m.MessageID {
					t.Fatal("attachment borrowed another source")
				}
				rows = append(rows, abeeOrdinaryResourceReceipt{SourceMessageID: f.SourceMessageID, Name: f.File.Name, SHA256: fmt.Sprintf("%x", sha256.Sum256(f.File.Data)), Status: "read"})
			}
			reply, _ := json.Marshal(map[string]any{"decision": "skip", "markdown": "", "resource_coverage": rows})
			asker := &ordinaryResourceAskerFake{ordinaryDailyAskerFake: ordinaryDailyAskerFake{reply: string(reply), snapshot: []map[string]any{{"type": "ai", "content": string(reply)}}}}
			input.Messages, input.Attachments = []larkopenapi.ChatMessage{m}, files
			if _, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input); err != nil {
				t.Fatalf("valid multi-attachment source must reach verified receipts: %v", err)
			}
			if len(asker.files) != 2 || asker.files[0].Name == asker.files[1].Name || string(asker.files[0].Data) == string(asker.files[1].Data) {
				t.Fatal("upload overwrote or merged distinct attachments")
			}
			again, _ := CollectAbeeDailyAttachments(context.Background(), lookup, []larkopenapi.ChatMessage{m})
			for i := range files {
				if again[i].File.Name != files[i].File.Name {
					t.Fatal("retry changed frozen attachment identity")
				}
			}
			if validateAbeeOrdinaryResourceReceipts(files, rows[:1]) == nil {
				t.Fatal("missing attachment receipt accepted")
			}
			rows[1].SHA256 = rows[0].SHA256
			if validateAbeeOrdinaryResourceReceipts(files, rows) == nil {
				t.Fatal("one attachment receipt substituted for the other")
			}
		})
	}
}

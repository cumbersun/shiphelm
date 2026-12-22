package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestAttachmentContentUsesOriginalNameWithoutChangingStorageKey(t *testing.T) {
	for _, entity := range []string{"requirement", "bug"} {
		t.Run(entity, func(t *testing.T) {
			logic, client := newAttachmentContentLogic("https://cdn.example.com/assets/artifact/dev/shared/material_123.md", []byte("# hello"))
			record := logic.svcCtx.AttachmentsModel.(*attachmentContentModel).record
			record.EntityType = entity
			record.FileName = "需求?说明%20（最终版）.md"
			result, err := logic.GetContent(record.Id)
			if err != nil {
				t.Fatal(err)
			}
			if result.FileName != record.FileName || result.MimeType != "text/markdown; charset=utf-8" || client.getKey != "artifact/dev/shared/material_123.md" {
				t.Fatalf("unexpected content=%+v key=%s", result, client.getKey)
			}
		})
	}
}

type filenameBugWorkItems struct{ model.BugWorkItemsModel }

func (*filenameBugWorkItems) FindWorkItemIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

type filenameBugBusiness struct{ model.BugBusinessModel }

func (*filenameBugBusiness) FindBusinessIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

type filenameBugAttachments struct {
	model.AttachmentsModel
	rows []*model.Attachments
}

func (m *filenameBugAttachments) FindByEntity(context.Context, string, string, int, int) ([]*model.Attachments, int64, error) {
	return m.rows, int64(len(m.rows)), nil
}

func TestBugDetailReturnsOriginalAttachmentName(t *testing.T) {
	row := &model.Attachments{Id: "attachment-1", EntityType: "bug", EntityId: "bug-1", FileUrl: "https://cdn.example.com/material_123.md", FileName: "BUG 说明（最终版）.md"}
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{
		BugWorkItemsModel: &filenameBugWorkItems{}, BugBusinessModel: &filenameBugBusiness{}, AttachmentsModel: &filenameBugAttachments{rows: []*model.Attachments{row}},
	}}
	result, err := NewBugLogic(context.Background(), service).fillBugData(&model.Bugs{Id: "bug-1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Attachments) != 1 || result.Attachments[0].FileName != row.FileName || result.Attachments[0].FileUrl != row.FileUrl {
		t.Fatalf("unexpected attachments %+v", result.Attachments)
	}
}

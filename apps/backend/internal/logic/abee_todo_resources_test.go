package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeTodoResourceLookupFake struct {
	failKey string
}

func (f abeeTodoResourceLookupFake) GetMessageResource(_ context.Context, _ string, attachment larkabee.LarkAttachment) (larkabee.UploadFile, error) {
	if attachment.Key == f.failKey {
		return larkabee.UploadFile{}, errors.New("download failed")
	}
	return larkabee.UploadFile{Name: attachment.Name, Data: []byte("bytes:" + attachment.Key)}, nil
}

func todoResourceMessage(id, typ, content string) larkopenapi.ChatMessage {
	message := todoEvidenceMessage(id, "")
	message.MsgType = typ
	message.Body.Content = content
	return message
}

func TestAbeeTodoResourceReaderBindsCompleteBytesToSource(t *testing.T) {
	messages := []larkopenapi.ChatMessage{
		todoResourceMessage("om_image", "image", `{"image_key":"img_1"}`),
		todoResourceMessage("om_sheet", "file", `{"file_key":"file_1","file_name":"plan.csv"}`),
	}
	resources, err := ReadAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{}, messages)
	if err != nil || len(resources) != 2 {
		t.Fatalf("resources=%+v err=%v", resources, err)
	}
	for i, resource := range resources {
		version, err := abeeTodoMessageVersion(messages[i])
		if err != nil || resource.SourceMessageID != messages[i].MessageID || resource.SourceVersion != version || len(resource.SHA256) != 64 || len(resource.File.Data) == 0 {
			t.Fatalf("unbound resource: %+v err=%v", resource, err)
		}
	}
	if resources[0].SHA256 == resources[1].SHA256 {
		t.Fatal("different resource bytes share a digest")
	}
}

func TestAbeeTodoResourceReaderFailsClosedOnPartialOrUnsupportedMaterial(t *testing.T) {
	good := todoResourceMessage("om_image", "image", `{"image_key":"img_1"}`)
	for name, messages := range map[string][]larkopenapi.ChatMessage{
		"download_failed":  {good, todoResourceMessage("om_sheet", "file", `{"file_key":"file_1","file_name":"plan.csv"}`)},
		"unsupported":      {todoResourceMessage("om_pdf", "file", `{"file_key":"file_2","file_name":"spec.pdf"}`)},
		"unparsed":         {todoResourceMessage("om_bad", "post", `{"content":[[{"tag":"img"}]]}`)},
		"partial_rich":     {todoResourceMessage("om_rich", "post", `{"content":[[{"tag":"img","image_key":"img_1"},{"tag":"img"}]]}`)},
		"object_and_image": {todoResourceMessage("om_link", "post", `{"content":[[{"tag":"a","href":"https://codrive.example/project-space/requirements/req-1"},{"tag":"img"}]]}`)},
		"audio":            {todoResourceMessage("om_audio", "audio", `{"file_key":"audio_1"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			if resources, err := ReadAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{failKey: "file_1"}, messages); err == nil || len(resources) != 0 {
				t.Fatalf("partial resource pack accepted: %+v, %v", resources, err)
			}
		})
	}
}

func TestTodoFormalObjectLinkReachesEvidenceWithoutClaimingPageRead(t *testing.T) {
	link := "https://gate-codriver-test.gatexsecurity.com/project-space/requirements/8c9bf442-a539-4a38-9971-64d0cf94f163?spaceId=3428b9e6-a5b3-424b-98fa-3f772af47e7e"
	for name, m := range map[string]larkopenapi.ChatMessage{
		"text": todoResourceMessage("om_link", "text", `{"text":"@_user_1 这个需求可以测试了 `+link+`"}`),
		"post": todoResourceMessage("om_link", "post", `{"content":[[{"tag":"text","text":"这个需求可以测试了"},{"tag":"a","text":"导出需求","href":"`+link+`"}]]}`),
	} {
		t.Run(name, func(t *testing.T) {
			resources, err := ReadAbeeTodoResources(context.Background(), nil, []larkopenapi.ChatMessage{m})
			if err != nil || len(resources) != 0 {
				t.Fatalf("object reference mistaken for unread attachment: %v", err)
			}
			start, end := todoEvidenceWindow()
			e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
			if err != nil || len(e.Sources) != 1 || len(e.Resources) != 0 {
				t.Fatalf("reference did not survive freeze: %v", err)
			}
		})
	}
}

func TestTodoExistingTaskLinksAreReferencesNotUnreadDocuments(t *testing.T) {
	const guid = "413c8a3e-c66f-48a0-8e21-02dadd8cabd1"
	for _, host := range []string{"applink.larksuite.com", "applink.feishu.cn"} {
		link := "https://" + host + "/client/todo/detail?guid=" + guid + "&suite_entity_num=t602842"
		for name, body := range map[string]string{"text": `{"text":"原任务补议程 ` + link + `（回归记录）"}`, "post": `{"content":[[{"tag":"a","href":"` + link + `","text":"原任务"},{"tag":"text","text":"议程补上回执核对"}]]}`} {
			t.Run(host+"/"+name, func(t *testing.T) {
				m := todoResourceMessage("om_link", name, body)
				if name == "text" {
					m.MsgType = "text"
				}
				r, err := ReadAbeeTodoResources(context.Background(), nil, []larkopenapi.ChatMessage{m})
				if err != nil || len(r) != 0 {
					t.Fatalf("Task reference blocked as unread material: %v", err)
				}
				start, end := todoEvidenceWindow()
				e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
				if err != nil || len(e.Sources) != 1 || len(e.Resources) != 0 {
					t.Fatalf("Task reference did not survive source freeze: %v", err)
				}
			})
		}
	}
	for _, link := range []string{"http://applink.larksuite.com/client/todo/detail?guid=" + guid, "https://applink.larksuite.com.evil.example/client/todo/detail?guid=" + guid, "https://applink.larksuite.com/client/todo/detail?guid=bad", "https://applink.larksuite.com/client/todo/detail?guid=" + guid + "&guid=" + guid, "https://applink.larksuite.com/client/todo/detail?guid=" + guid + "&redirect=https://example.com/document", "https://example.com/document"} {
		body, _ := json.Marshal(map[string]string{"text": "读取以下资料再处理 " + link})
		m := todoResourceMessage("om_bad", "text", string(body))
		if r, err := ReadAbeeTodoResources(context.Background(), nil, []larkopenapi.ChatMessage{m}); err != nil || len(r) != 0 {
			t.Fatalf("reference fetched or rejected: %s", link)
		}
		start, end := todoEvidenceWindow()
		e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
		if err != nil {
			t.Fatal(err)
		}
		if !abeeTodoSourceHasUnreadReferences(e, "om_bad") || validateAbeeTodoContextIndependence(e, "om_bad", "", "create") == nil {
			t.Fatalf("untrusted URL gained trusted/read semantics: %s", link)
		}
	}
}

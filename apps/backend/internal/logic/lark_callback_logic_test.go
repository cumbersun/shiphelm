package logic

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/zeromicro/go-zero/core/logx"
)

type fakeReqStore struct {
	byID map[string]*model.Requirements
	byNo map[string]*model.Requirements
}

func (f fakeReqStore) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	row, ok := f.byID[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return row, nil
}

func (f fakeReqStore) FindOneByRequirementNo(_ context.Context, no string) (*model.Requirements, error) {
	row, ok := f.byNo[no]
	if !ok {
		return nil, model.ErrNotFound
	}
	return row, nil
}

type fakeTitled struct {
	title   string
	deleted bool
	err     error
}

func (f fakeTitled) FindOne(context.Context, string) (string, bool, error) {
	return f.title, f.deleted, f.err
}

type fakeTopic struct {
	title string
	err   error
}

func (f fakeTopic) Get(context.Context, string) (string, error) {
	return f.title, f.err
}

type fakeQueryView struct {
	byID map[string]*model.QueryView
}

func (f fakeQueryView) FindOne(_ context.Context, id string) (*model.QueryView, error) {
	row, ok := f.byID[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return row, nil
}

func newPreviewLogic() *LarkCallbackLogic {
	return &LarkCallbackLogic{
		Logger: logx.WithContext(context.Background()),
		ctx:    context.Background(),
		cfg:    config.LarkCallbackConf{Enabled: true, VerificationToken: "tok", ImageKey: "img_v3_x"},
		req: fakeReqStore{
			byID: map[string]*model.Requirements{
				"6c0b6bee-3423-4520-9d61-9b1e643f81c1": {Id: "6c0b6bee-3423-4520-9d61-9b1e643f81c1", Title: "Nacos集群拆分-现货"},
			},
			byNo: map[string]*model.Requirements{
				"REQ-9": {Id: "id-9", Title: "按编号命中", RequirementNo: "REQ-9"},
			},
		},
		bug:     fakeTitled{title: "精度格式整改"},
		mission: fakeTitled{title: "临时排期"},
		proj:    fakeTitled{title: "统一账户"},
		iter:    fakeTitled{title: "Q3迭代"},
		view: fakeQueryView{byID: map[string]*model.QueryView{
			"view-1": {Name: "全部需求", Entity: "requirement"},
			"cal-1":  {Name: "Q1排期", Entity: "schedule"},
		}},
		topic: fakeTopic{title: "排期讨论"},
	}
}

func TestLarkCallback_Challenge(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	body := []byte(`{"challenge":"c-1","token":"tok","type":"url_verification"}`)
	out := l.Handle(body, "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d", out.Status)
	}
	got := out.Body.(map[string]string)["challenge"]
	if got != "c-1" {
		t.Fatalf("challenge %q", got)
	}
}

func TestLarkCallback_ChallengeEncrypted(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	l.cfg.EncryptKey = "enc-key"
	inner := `{"challenge":"c-enc","token":"tok","type":"url_verification"}`
	payload, _ := json.Marshal(map[string]string{"encrypt": encryptAES(t, "enc-key", []byte(inner))})
	out := l.Handle(payload, "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d body=%v", out.Status, out.Body)
	}
	if out.Body.(map[string]string)["challenge"] != "c-enc" {
		t.Fatalf("body %+v", out.Body)
	}
}

func TestLarkCallback_EncryptKeyRejectsPlaintext(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	l.cfg.EncryptKey = "enc-key"
	out := l.Handle([]byte(`{"challenge":"c-1","token":"tok","type":"url_verification"}`), "", "", "")
	if out.Status != http.StatusBadRequest {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkCallback_TokenMismatch(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	out := l.Handle([]byte(`{"challenge":"c-1","token":"nope","type":"url_verification"}`), "", "", "")
	if out.Status != http.StatusUnauthorized {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkCallback_Disabled(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	l.cfg.Enabled = false
	out := l.Handle([]byte(`{}`), "", "", "")
	if out.Status != http.StatusNotFound {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkCallback_PreviewEntities(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	cases := []struct {
		url  string
		want string
	}{
		{"https://gate-codriver.gatexsecurity.com/project-space/requirements/6c0b6bee-3423-4520-9d61-9b1e643f81c1", "[需求] Nacos集群拆分-现货"},
		{"https://gate-codriver.gatexsecurity.com/project-space/requirements/6c0b6bee-3423-4520-9d61-9b1e643f81c1?spaceId=e5cb0368-085e-45ea-8f34-6d715e26da8a&viewId=requirements_system_mine_participated", "[需求] Nacos集群拆分-现货"},
		{"https://x.test/project-space/requirements-v2?viewId=requirements_system_mine_participated", "Codrive 需求列表"},
		{"https://x.test/board/REQ-9", "[需求] 按编号命中"},
		{"https://x.test/project-space/bugs/bug-1/execute", "[BUG] 精度格式整改"},
		{"https://x.test/project-space/tasks?spaceId=s1&independentTask=m-1", "[任务] 临时排期"},
		{"https://gate-codriver-test.gatexsecurity.com/project-space/tasks?spaceId=882b77e3-e87e-47a9-9c1c-fc4c6e3a3aba&independentTask=m-1", "[任务] 临时排期"},
		{"https://x.test/project-space/tasks?spaceId=s1", "Codrive 任务列表"},
		{"https://x.test/project-space/projects/p-1", "[项目] 统一账户"},
		{"https://x.test/project-space/view-management/view-1", "[视图] 全部需求"},
		{"https://x.test/project-space/resource-calendar/cal-1", "[资源日历] Q1排期"},
		{"https://x.test/project-space/resource-calendar/view-1", "[资源日历]"},
		{"https://x.test/project-space/view-management/cal-1", "[视图]"},
		{"https://x.test/topics/top_1", "[话题] 排期讨论"},
		{"https://x.test/project-space/projects", "Codrive 项目列表"},
		{"https://x.test/project-space/resource-calendar?spaceId=s1", "Codrive 资源日历列表"},
		{"https://x.test/project-space/sprints", "Codrive 迭代列表"},
		{"https://x.test/project-space/sprints?iterationId=it-1", "[迭代] Q3迭代"},
		{"https://x.test/project-space/space-management?spaceId=s1", "Codrive 空间配置"},
		{"https://x.test/project-space/requirements-v2?previewRequirementId=6c0b6bee-3423-4520-9d61-9b1e643f81c1", "[需求] Nacos集群拆分-现货"},
		{"https://x.test/project-space/projects?previewProjectId=p-1", "[项目] 统一账户"},
		{"https://x.test/project-space/view-management/view-1?previewId=6c0b6bee-3423-4520-9d61-9b1e643f81c1", "[需求] Nacos集群拆分-现货"},
		{"https://x.test/project-space/resource-calendar/cal-1?previewId=6c0b6bee-3423-4520-9d61-9b1e643f81c1", "[需求] Nacos集群拆分-现货"},
		{"https://x.test/project-space/projects/p-1?previewId=6c0b6bee-3423-4520-9d61-9b1e643f81c1", "[需求] Nacos集群拆分-现货"},
		{"https://x.test/project-space/projects/p-1?requirementId=6c0b6bee-3423-4520-9d61-9b1e643f81c1", "[需求] Nacos集群拆分-现货"},
		{"https://x.test/project-space/projects/p-1?requirementId=6c0b6bee-3423-4520-9d61-9b1e643f81c1&bugId=bug-1", "[BUG] 精度格式整改"},
		{"https://x.test/unknown/path", "[Codrive]"},
	}
	for _, tc := range cases {
		payload, _ := json.Marshal(map[string]any{
			"schema": "2.0",
			"header": map[string]string{"event_type": "url.preview.get", "token": "tok"},
			"event":  map[string]any{"context": map[string]string{"url": tc.url}},
		})
		out := l.Handle(payload, "", "", "")
		if out.Status != http.StatusOK {
			t.Fatalf("%s status %d", tc.url, out.Status)
		}
		resp := out.Body.(larkPreviewResp)
		if resp.Inline.I18nTitle["zh_cn"] != tc.want {
			t.Fatalf("%s: got %q want %q", tc.url, resp.Inline.I18nTitle["zh_cn"], tc.want)
		}
		if resp.Inline.ImageKey != "img_v3_x" {
			t.Fatalf("image_key %q", resp.Inline.ImageKey)
		}
	}
}

func TestLarkCallback_DeletedRequirementFallsBack(t *testing.T) {
	t.Parallel()
	l := newPreviewLogic()
	l.req = fakeReqStore{byID: map[string]*model.Requirements{
		"gone": {Id: "gone", Title: "已删", DeletedAt: sql.NullTime{Time: time.Now(), Valid: true}},
	}}
	payload, _ := json.Marshal(map[string]any{
		"header": map[string]string{"event_type": "url.preview.get", "token": "tok"},
		"event":  map[string]any{"context": map[string]string{"url": "https://x.test/board/gone"}},
	})
	out := l.Handle(payload, "", "", "")
	resp := out.Body.(larkPreviewResp)
	if resp.Inline.I18nTitle["zh_cn"] != "[需求]" {
		t.Fatalf("got %q", resp.Inline.I18nTitle["zh_cn"])
	}
}

func TestNewLarkCallbackLogic_DisabledConfig(t *testing.T) {
	t.Parallel()
	l := NewLarkCallbackLogic(context.Background(), nil)
	out := l.Handle([]byte(`{}`), "", "", "")
	if out.Status != http.StatusNotFound {
		t.Fatalf("status %d", out.Status)
	}
}

func encryptAES(t *testing.T, encryptKey string, plain []byte) string {
	t.Helper()
	sum := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		t.Fatal(err)
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := append(append([]byte{}, plain...), make([]byte, pad)...)
	for i := range pad {
		padded[len(plain)+i] = byte(pad)
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
	return base64.StdEncoding.EncodeToString(append(iv, ct...))
}

type fakeFeedbackPreview struct {
	row *repo.FeedbackTicketRecord
	err error
}

func (f fakeFeedbackPreview) FindOne(context.Context, string) (*repo.FeedbackTicketRecord, error) {
	return f.row, f.err
}

func TestLarkCallback_FeedbackShareTitle(t *testing.T) {
	for _, tc := range []struct {
		name, url, title, want string
		missing                bool
		err                    error
	}{
		{name: "copied drawer link", url: "https://gate-codriver-test.gatexsecurity.com/project-space/feedbacks?spaceId=s1&viewId=feedback_system_all&feedbackId=fb-1", title: "问题单标题", want: "[反馈] 问题单标题"},
		{name: "notification detail link", url: "https://gate-codriver-test.gatexsecurity.com/project-space/feedbacks/fb-1?spaceId=s1", title: "建议单标题", want: "[反馈] 建议单标题"},
		{name: "custom view", url: "https://x.test/project-space/feedbacks?viewId=6c0b6bee-3423-4520-9d61-9b1e643f81c1&feedbackId=fb-1", title: "反馈标题", want: "[反馈] 反馈标题"},
		{name: "missing row", url: "https://x.test/project-space/feedbacks/fb-1", title: "已删除标题", missing: true, want: "[反馈]"},
		{name: "missing", url: "https://x.test/project-space/feedbacks/fb-1", err: model.ErrNotFound, want: "[反馈]"},
		{name: "list", url: "https://x.test/project-space/feedbacks?spaceId=s1&viewId=feedback_system_all", want: "Codrive 反馈列表"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newPreviewLogic()
			var row *repo.FeedbackTicketRecord
			if !tc.missing {
				row = &repo.FeedbackTicketRecord{ID: "fb-1", Title: tc.title}
			}
			l.feedback = fakeFeedbackPreview{row: row, err: tc.err}
			body, _ := json.Marshal(map[string]any{"header": map[string]string{"event_type": "url.preview.get", "token": "tok"}, "event": map[string]any{"context": map[string]string{"url": tc.url}}})
			out := l.Handle(body, "", "", "")
			b, _ := json.Marshal(out.Body)
			var wire struct {
				Inline struct {
					Titles map[string]string `json:"i18n_title"`
				} `json:"inline"`
			}
			if err := json.Unmarshal(b, &wire); err != nil {
				t.Fatal(err)
			}
			if out.Status != http.StatusOK || wire.Inline.Titles["zh_cn"] != tc.want {
				t.Fatalf("status=%d body=%s want=%q", out.Status, b, tc.want)
			}
		})
	}
}

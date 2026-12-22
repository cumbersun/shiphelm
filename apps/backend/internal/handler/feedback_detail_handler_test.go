package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type feedbackDetailStore struct {
	repo.FeedbackRepository
	ticket      *repo.FeedbackTicketRecord
	submissions []repo.FeedbackSubmissionRecord
	people      []repo.FeedbackParticipantRecord
	err         error
	reads       int
}

func (s *feedbackDetailStore) FindOne(context.Context, string) (*repo.FeedbackTicketRecord, error) {
	return s.ticket, nil
}
func (s *feedbackDetailStore) Participants(context.Context, string) ([]repo.FeedbackParticipantRecord, error) {
	s.reads++
	return s.people, s.err
}
func (s *feedbackDetailStore) Links(context.Context, string) ([]repo.FeedbackLinkRecord, error) {
	return []repo.FeedbackLinkRecord{}, nil
}
func (s *feedbackDetailStore) SubmissionsByIDs(_ context.Context, id string, ids []string) ([]repo.FeedbackSubmissionRecord, error) {
	if id != s.ticket.ID || len(ids) != len(s.submissions) {
		panic("submission pointers lost")
	}
	return s.submissions, nil
}
func (s *feedbackDetailStore) Attachments(context.Context, string) ([]repo.FeedbackAttachmentRecord, error) {
	return []repo.FeedbackAttachmentRecord{}, nil
}
func feedbackDetailHTTP(s *feedbackDetailStore, user, scope string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/feedbacks/feedback-a", nil)
	r = pathvar.WithVars(r, map[string]string{"id": "feedback-a"})
	ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}, "owner_authorized_business_ids": []string{"business-a"}})
	w := httptest.NewRecorder()
	GetFeedbackDetailHandler(&svc.ServiceContext{FeedbackRepo: s})(w, r.WithContext(ctx))
	return w
}
func TestFeedbackDetailTypeAndCurrentModuleContract(t *testing.T) {
	for _, tc := range []struct{ kind, stage, step, draft, current, foreign string }{
		{"suggestion", "processing", "suggestion_evaluation", `{"suggestionEvaluation":{"reply":"建议回复"},"confirmation":{"comment":"旧草稿"}}`, "suggestionEvaluation", "issueEvaluation"},
		{"issue", "processing", "issue_processing", `{"issueEvaluation":{"comment":"QC草稿"},"issueProcessing":{"rootCause":"历史根因"},"confirmation":{"comment":"旧草稿"}}`, "issueEvaluation", "issueProcessing"},
		{"issue", "pending_confirmation", "ts_confirmation", `{"issueProcessing":{"rootCause":"旧草稿"},"confirmation":{"comment":"确认意见"}}`, "confirmation", "issueProcessing"},
		{"suggestion", "pending_review", "ts_review", `{"review":{"timeliness":"检查通过","accuracy":"检查通过","resolutionRate":"检查通过"}}`, "review", "analysis"},
		{"issue", "pending_review", "ts_review", `{"review":{"timeliness":{"result":"持续提升","problemDescription":"时效性问题"},"analysis":{"result":"检查通过"},"accuracy":{"result":"检查通过"},"reasonableness":{"result":"检查通过"},"productSuggestion":"无"}}`, "review", "resolutionRate"},
		{"issue", "closed", "closed", `{"confirmation":{"comment":"旧草稿"}}`, "", "confirmation"},
	} {
		t.Run(tc.kind+"/"+tc.step, func(t *testing.T) {
			s := &feedbackDetailStore{ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), FeedbackType: tc.kind, Title: "反馈详情", Stage: tc.stage, CurrentStep: tc.step, Version: 3, CycleNo: 1, NodeAttempt: 3, NodeData: repo.JSONBytes(tc.draft), NodeResultValidity: repo.JSONBytes(`{}`), UserInfo: repo.JSONBytes(`{"uid":"123","walletAddress":"0xabc"}`)}}
			w := feedbackDetailHTTP(s, "reader", "space-a")
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			var body struct {
				Code int `json:"code"`
				Data struct {
					FeedbackType   string                     `json:"feedbackType"`
					NodeData       map[string]json.RawMessage `json:"nodeData"`
					NodeResults    map[string]json.RawMessage `json:"nodeResults"`
					AllowedActions []json.RawMessage          `json:"allowedActions"`
					Attachments    []json.RawMessage          `json:"attachments"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Code != 200 || body.Data.FeedbackType != tc.kind || body.Data.NodeResults == nil || body.Data.Attachments == nil || body.Data.AllowedActions == nil {
				t.Fatal(w.Body.String())
			}
			if tc.current == "" {
				if len(body.Data.NodeData) != 0 {
					t.Fatal("closed returned editable draft")
				}
			} else if len(body.Data.NodeData) != 1 || body.Data.NodeData[tc.current] == nil {
				t.Fatal("wrong current module", w.Body.String())
			}
			if _, ok := body.Data.NodeData[tc.foreign]; ok {
				t.Fatal("unrelated module returned")
			}
		})
	}
}
func TestFeedbackDetailCumulativeResultsKeepQCAfterReturn(t *testing.T) {
	s := &feedbackDetailStore{ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), FeedbackType: "issue", Stage: "processing", CurrentStep: "issue_evaluation", NodeData: repo.JSONBytes(`{"issueEvaluation":{"comment":"重新编辑"},"issueProcessing":{"rootCause":"旧字段仅保留"}}`), NodeResultValidity: repo.JSONBytes(`{"issueEvaluation":{"submissionId":"qc","submittedVersion":1,"cycleNo":1,"nodeAttempt":2,"valid":true},"issueProcessing":{"submissionId":"processing","submittedVersion":2,"cycleNo":1,"nodeAttempt":3,"valid":false}}`)}, submissions: []repo.FeedbackSubmissionRecord{
		{ID: "qc", FeedbackID: "feedback-a", ModuleKey: "issueEvaluation", SubmittedBy: "QC", SubmittedAt: time.Now(), SubmittedVersion: 1, CycleNo: 1, NodeAttempt: 2, Snapshot: repo.JSONBytes(`{"data":{"comment":"QC已提交"},"attachmentIds":[]}`)},
		{ID: "processing", FeedbackID: "feedback-a", ModuleKey: "issueProcessing", SubmittedBy: "处理人", SubmittedAt: time.Now(), SubmittedVersion: 2, CycleNo: 1, NodeAttempt: 3, Snapshot: repo.JSONBytes(`{"data":{"rootCause":"旧处理结果"},"attachmentIds":[]}`)},
	}}
	w := feedbackDetailHTTP(s, "reader", "space-a")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, value := range []string{"QC已提交", "旧处理结果", "重新编辑", `"valid":true`, `"valid":false`} {
		if !strings.Contains(w.Body.String(), value) {
			t.Fatal("lost cumulative result", value, w.Body.String())
		}
	}
	s.submissions[0].FeedbackID = "foreign"
	w = feedbackDetailHTTP(s, "reader", "space-a")
	if w.Code != 500 || strings.Contains(w.Body.String(), "QC已提交") {
		t.Fatal("foreign pointer leaked", w.Body.String())
	}
}

func TestFeedbackDetailIssueTypeVisibilityFollowsConclusion(t *testing.T) {
	for _, conclusion := range []string{"确认 Bug", "非 Bug", "无法判断", ""} {
		s := &feedbackDetailStore{ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), FeedbackType: "issue", Stage: "processing", CurrentStep: "issue_evaluation", NodeData: repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"` + conclusion + `"}}`), NodeResultValidity: repo.JSONBytes(`{}`)}}
		w := feedbackDetailHTTP(s, "reader", "space-a")
		var body struct {
			Data struct {
				FieldRules map[string]struct {
					Visible bool `json:"visible"`
				} `json:"fieldRules"`
			} `json:"data"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal(w.Body.String())
		}
		if body.Data.FieldRules["issueEvaluation.issueType"].Visible != (conclusion == "确认 Bug") {
			t.Fatalf("%s: incorrect issue type visibility %s", conclusion, w.Body.String())
		}
		if _, exists := body.Data.FieldRules["issueEvaluation.qcConclusion"]; exists {
			t.Fatal("deleted QC field remains editable")
		}
	}
}
func TestFeedbackDetailDoesNotAdvertiseNodeActionsToUnassignedDemoReader(t *testing.T) {
	for _, tc := range []struct {
		kind, stage, step, action string
		suspended                 bool
	}{
		{"suggestion", "pending_acceptance", "acceptance", "", false},
		{"issue", "pending_acceptance", "acceptance", "", false},
		{"suggestion", "processing", "suggestion_evaluation", "submit_processing,suspend", false},
		{"suggestion", "processing", "suggestion_evaluation", "resume", true},
		{"issue", "pending_confirmation", "ts_confirmation", "resume", true},
		{"issue", "pending_confirmation", "ts_confirmation", "confirm_pass,return_processing,suspend", false},
		{"issue", "processing", "issue_processing", "submit_processing", false},
		{"suggestion", "pending_review", "ts_review", "close,return_confirmation", false},
		{"issue", "closed", "closed", "reopen", false},
	} {
		t.Run(tc.kind+"/"+tc.stage+"/"+tc.action, func(t *testing.T) {
			s := &feedbackDetailStore{ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), FeedbackType: tc.kind, Stage: tc.stage, CurrentStep: tc.step, IsSuspended: tc.suspended, NodeData: repo.JSONBytes(`{}`), NodeResultValidity: repo.JSONBytes(`{}`)}}
			for _, mode := range []struct {
				enabled bool
				space   string
				want    string
			}{
				{true, "space-a", ""}, {false, "space-a", ""}, {true, "foreign-space", ""},
			} {
				r := httptest.NewRequest(http.MethodGet, "/api/feedbacks/feedback-a", nil)
				r = pathvar.WithVars(r, map[string]string{"id": "feedback-a"})
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "reader")
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space-a"}, "owner_authorized_business_ids": []string{"business-a"}})
				service := &svc.ServiceContext{FeedbackRepo: s, Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: mode.enabled, SpaceIDs: []string{mode.space}}}}
				w := httptest.NewRecorder()
				GetFeedbackDetailHandler(service)(w, r.WithContext(ctx))
				if w.Code != 200 {
					t.Fatal(w.Code, w.Body.String())
				}
				var response struct {
					Data struct {
						AllowedActions []struct{ Code string }
						FieldRules     map[string]struct{ ReadOnly bool }
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if mode.want == "" {
					if len(response.Data.AllowedActions) != 0 {
						t.Fatal("advertised unavailable action", w.Body.String())
					}
				} else {
					codes := []string{}
					for _, a := range response.Data.AllowedActions {
						codes = append(codes, a.Code)
					}
					if strings.Join(codes, ",") != mode.want {
						t.Fatal(w.Body.String())
					}
				}
				for field, rule := range response.Data.FieldRules {
					if !rule.ReadOnly && (mode.want == "" || tc.suspended || tc.stage == "pending_acceptance" || tc.stage == "closed") {
						t.Fatal("advertised unimplemented field edit", field)
					}
				}
			}
		})
	}
}

func TestFeedbackDetailScopeAndStorageFailure(t *testing.T) {
	for _, tc := range []struct {
		name, user, scope string
		err               error
		status            int
	}{
		{"anonymous", "", "space-a", nil, 401}, {"foreign", "reader", "space-b", nil, 403}, {"database failure", "reader", "space-a", errors.New("private database"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &feedbackDetailStore{ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), FeedbackType: "issue", Stage: "pending_acceptance", CurrentStep: "acceptance", NodeData: repo.JSONBytes(`{}`), NodeResultValidity: repo.JSONBytes(`{}`)}, err: tc.err}
			w := feedbackDetailHTTP(s, tc.user, tc.scope)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "private database") {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.status != 500 && s.reads != 0 {
				t.Fatal("unauthorized details queried")
			}
		})
	}
}

func TestFeedbackDetailAcceptanceOnlyCreatorOrSystemAdmin(t *testing.T) {
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		for _, actor := range []struct {
			name, role string
			admin      bool
			want       bool
		}{
			{"TS only", "TS", false, false}, {"assigned", role, false, false}, {"creator", "TS", false, true},
			{"watcher", "WATCHER", false, false}, {"unassigned", "", false, false},
			{"system admin", "", true, true},
		} {
			t.Run(kind+"/"+actor.name, func(t *testing.T) {
				row := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), FeedbackType: kind, Stage: "pending_acceptance", CurrentStep: "acceptance", NodeData: repo.JSONBytes(`{}`), NodeResultValidity: repo.JSONBytes(`{}`)}
				row.CreatedBy = "creator"
				if actor.name == "creator" {
					row.CreatedBy = "reader"
				}
				store := &feedbackDetailStore{ticket: row}
				if actor.role != "" {
					store.people = []repo.FeedbackParticipantRecord{{FeedbackID: row.ID, UserID: "reader", RoleCode: actor.role}}
				}
				service := &svc.ServiceContext{FeedbackRepo: store, Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: true, SpaceIDs: []string{"space-a"}}}}
				r := httptest.NewRequest(http.MethodGet, "/api/feedbacks/feedback-a", nil)
				r = pathvar.WithVars(r, map[string]string{"id": row.ID})
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "reader")
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space-a"}, "owner_authorized_business_ids": []string{"business-a"}, "is_system_admin": actor.admin})
				w := httptest.NewRecorder()
				GetFeedbackDetailHandler(service)(w, r.WithContext(ctx))
				if w.Code != 200 {
					t.Fatal(w.Code, w.Body.String())
				}
				var response struct {
					Data struct{ AllowedActions []struct{ Code string } }
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				accept := false
				for _, a := range response.Data.AllowedActions {
					accept = accept || a.Code == "accept"
				}
				if accept != actor.want {
					t.Fatalf("accept=%v want=%v body=%s", accept, actor.want, w.Body.String())
				}
			})
		}
	}
}

func TestFeedbackDetailCrossBusinessRequiresParticipation(t *testing.T) {
	removedAt := time.Now()
	for _, tc := range []struct {
		name   string
		people []repo.FeedbackParticipantRecord
		status int
	}{
		{"unrelated", nil, http.StatusForbidden},
		{"watcher", []repo.FeedbackParticipantRecord{{FeedbackID: "feedback-a", UserID: "reader", RoleCode: "WATCHER"}}, http.StatusOK},
		{"removed watcher", []repo.FeedbackParticipantRecord{{FeedbackID: "feedback-a", UserID: "reader", RoleCode: "WATCHER", DeletedAt: &removedAt}}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &feedbackDetailStore{
				ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("other-business"),
					FeedbackType: "suggestion", Stage: "pending_acceptance", CurrentStep: "acceptance",
					NodeData: repo.JSONBytes(`{}`), NodeResultValidity: repo.JSONBytes(`{}`)},
				people: tc.people,
			}
			w := feedbackDetailHTTP(store, "reader", "space-a")
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.status, w.Body.String())
			}
		})
	}
}

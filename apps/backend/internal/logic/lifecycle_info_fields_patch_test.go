package logic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/core/logx"
)

type infoFieldsRequirementStore struct {
	*sitesRequirementStore
	infoUpdates int
	failure     error
}

func (s *infoFieldsRequirementStore) UpdateInfoReviewFields(_ context.Context, _ string, requirementType, complexity *string, clientTypes *[]string) error {
	if s.failure != nil {
		return s.failure
	}
	s.infoUpdates++
	if requirementType != nil {
		s.row.InfoReviewRequirementType = sql.NullString{String: *requirementType, Valid: true}
	}
	if complexity != nil {
		s.row.InfoReviewComplexity = sql.NullString{String: *complexity, Valid: true}
	}
	if clientTypes != nil {
		s.row.InfoReviewClientTypes = append([]string{}, (*clientTypes)...)
	}
	return nil
}

func TestRequirementInfoFieldsPatchIndependentOfNodesAndReview(t *testing.T) {
	for _, raw := range []string{
		`{"infoReviewRequirementType":"其它"}`,
		`{"infoReviewComplexity":"L3"}`,
		`{"infoReviewClientTypes":["web","BE"]}`,
		`{"infoReviewRequirementType":"","infoReviewComplexity":"","infoReviewClientTypes":[]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			row := &model.Requirements{Id: "req", Title: "Original", Status: "ACTIVE", Extra: "{}", InfoReviewSites: []string{"AU"}}
			store := &infoFieldsRequirementStore{sitesRequirementStore: &sitesRequirementStore{row: row}}
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
			var req types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				t.Fatal(err)
			}
			out, err := l.patchRequirementInTx("req", &req)
			if err != nil {
				t.Fatal(err)
			}
			body := sidebarJSON(t, out)
			var expected map[string]any
			if err := json.Unmarshal([]byte(raw), &expected); err != nil {
				t.Fatal(err)
			}
			for key, want := range expected {
				if !reflect.DeepEqual(body[key], want) {
					t.Fatalf("%s=%#v want %#v", key, body[key], want)
				}
			}
			if store.infoUpdates != 1 || store.updates != 0 || store.siteUpdates != 0 || store.lockReads != 1 || store.row.Status != "ACTIVE" || store.row.Title != "Original" || !reflect.DeepEqual([]string(store.row.InfoReviewSites), []string{"AU"}) {
				t.Fatalf("independent save touched other fields/process: %+v", store)
			}
		})
	}
}

func TestRequirementInfoFieldsPatchKeepsValidationFreezeAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, raw, status string
		fail              error
		wantErr           bool
	}{
		{"invalid type", `{"infoReviewRequirementType":"UNKNOWN"}`, "ACTIVE", nil, true},
		{"invalid complexity", `{"infoReviewComplexity":"L99"}`, "ACTIVE", nil, true},
		{"invalid client", `{"infoReviewClientTypes":["UNKNOWN"]}`, "ACTIVE", nil, true},
		{"duplicate client", `{"infoReviewClientTypes":["web","web"]}`, "ACTIVE", nil, true},
		{"completed", `{"infoReviewComplexity":"L2"}`, "DONE", nil, true},
		{"terminated", `{"infoReviewComplexity":"L2"}`, "TERMINATED", nil, true},
		{"storage failure", `{"infoReviewComplexity":"L2"}`, "ACTIVE", errors.New("storage failed"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &infoFieldsRequirementStore{sitesRequirementStore: &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: tc.status, Extra: "{}"}}, failure: tc.fail}
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
			var req types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(tc.raw), &req); err != nil {
				t.Fatal(err)
			}
			_, err := l.patchRequirementInTx("req", &req)
			if err == nil || store.infoUpdates != 0 || store.updates != 0 || store.siteUpdates != 0 {
				t.Fatalf("invalid/frozen/failed edit persisted: err=%v store=%+v", err, store)
			}
			if tc.fail != nil && !errors.Is(err, tc.fail) {
				t.Fatalf("lost storage failure: %v", err)
			}
		})
	}
}

func TestRequirementInfoFieldsPatchKeepsAuthorizationAndUntouchedFields(t *testing.T) {
	for _, authorized := range []bool{false, true} {
		t.Run(map[bool]string{false: "unauthenticated", true: "existing creator permission"}[authorized], func(t *testing.T) {
			store := &infoFieldsRequirementStore{sitesRequirementStore: &sitesRequirementStore{row: &model.Requirements{
				Id: "req", Status: "ACTIVE", Extra: "{}", CreatedBy: sql.NullString{String: "creator", Valid: true},
				InfoReviewRequirementType: sql.NullString{String: "其它", Valid: true}, InfoReviewClientTypes: []string{"BE"}, InfoReviewSites: []string{"AU"},
			}}}
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			ctx := context.Background()
			if authorized {
				ctx = ctxWithUserAndPermission("creator", map[string]interface{}{})
			}
			complexity := "L2"
			_, err := NewLifecycleAPILogic(ctx, sc).patchRequirementInTx("req", &types.LifecyclePatchRequirementRequest{InfoReviewComplexity: &complexity})
			if !authorized {
				if err == nil || store.infoUpdates != 0 || store.updates != 0 {
					t.Fatalf("unauthenticated fields edit allowed: %v", err)
				}
				return
			}
			if err != nil || store.infoUpdates != 1 || store.row.InfoReviewComplexity.String != "L2" || store.row.InfoReviewRequirementType.String != "其它" || !reflect.DeepEqual([]string(store.row.InfoReviewClientTypes), []string{"BE"}) || !reflect.DeepEqual([]string(store.row.InfoReviewSites), []string{"AU"}) {
				t.Fatalf("partial edit affected unselected fields: %+v err=%v", store.row, err)
			}
		})
	}
}

func TestMixedInfoFieldsPatchRechecksFrozenStateAtLateLock(t *testing.T) {
	store := &infoFieldsRequirementStore{sitesRequirementStore: &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: "ACTIVE", Extra: "{}"}}}
	store.beforeLateLock = func() { store.row.Status = "DONE" }
	sc := &svc.ServiceContext{}
	sc.RequirementsModel = store
	title, complexity := "Edit", "L2"
	_, err := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc).patchRequirementInTx("req", &types.LifecyclePatchRequirementRequest{Title: &title, InfoReviewComplexity: &complexity})
	if !errors.Is(err, ErrRequirementCompleted) || store.infoUpdates != 0 || store.updates != 0 || store.siteUpdates != 0 || store.row.Status != "DONE" {
		t.Fatalf("mixed edit resurrected completed requirement: error=%v row=%+v", err, store.row)
	}
}

func TestRequirementTypeNoticeLogsChineseEnumValue(t *testing.T) {
	matched := []string{
		"链上/WEB3/钱包/合约交互",
		"交易产品/订单/策略",
		"资产/资金/账户/支付/法币",
		"增长/营销/触达/运营/活动",
		"注册/登录/KYC/安全",
		"合规/风控/用户治理/清退",
	}
	silent := []string{"其它", "页面/UI/内容/SEO/多语言", "OTHER", "WEB3", "ON_CHAIN"}
	for _, value := range append(append([]string{}, matched...), silent...) {
		t.Run(value, func(t *testing.T) {
			var logs bytes.Buffer
			old := logx.Reset()
			logx.SetWriter(logx.NewWriter(&logs))
			defer logx.SetWriter(old)
			store := &infoFieldsRequirementStore{sitesRequirementStore: &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: "ACTIVE", Extra: "{}"}}}
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			requirementType := value
			_, err := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc).patchRequirementInTx("req", &types.LifecyclePatchRequirementRequest{InfoReviewRequirementType: &requirementType})
			noticed := false
			for _, want := range matched {
				if want == value {
					noticed = true
				}
			}
			if noticed {
				if err != nil || store.infoUpdates != 1 || strings.Count(logs.String(), value) != 1 {
					t.Fatalf("chinese enum value was not logged once: err=%v updates=%d logs=%s", err, store.infoUpdates, logs.String())
				}
				return
			}
			if strings.Contains(logs.String(), "requirement-type") {
				t.Fatalf("non-target value logged: %s", logs.String())
			}
		})
	}
}

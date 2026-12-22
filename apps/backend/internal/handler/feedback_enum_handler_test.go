package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type feedbackEnumStore struct {
	rows    []*model.EnumConfigs
	err     error
	entity  string
	keys    []string
	showAll bool
}

func (s *feedbackEnumStore) FindByEntityTypeAndKeys(_ context.Context, entity string, keys []string, showAll bool) ([]*model.EnumConfigs, error) {
	s.entity, s.keys, s.showAll = entity, keys, showAll
	return s.rows, s.err
}

func TestFeedbackSuggestionEnumHandler(t *testing.T) {
	want := []string{"功能优化", "交互优化", "文案优化", "新增功能", "配置修改"}
	for _, keys := range []string{"suggestion_type,issue_type", ""} {
		t.Run("missing_dictionary_"+keys, func(t *testing.T) {
			store := &feedbackEnumStore{}
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{EnumConfigsModel: store}}
			w := httptest.NewRecorder()
			ListEnumsHandler(service)(w, httptest.NewRequest(http.MethodGet, "/api/enums?entityType=feedback&keys="+keys, nil))
			var response types.EnumsResp
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
				t.Fatalf("invalid response: %d %s", w.Code, w.Body.String())
			}
			var got []string
			for _, item := range response.Data["suggestion_type"] {
				got = append(got, item.CnValue)
				if item.Key == "" || !item.IsActive {
					t.Errorf("invalid option: %+v", item)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("suggestion types = %v, want %v", got, want)
			}
			if response.Code != 0 || store.entity != "feedback" {
				t.Fatalf("contract mismatch: %+v", response)
			}
		})
	}
	t.Run("configured_dictionary_and_show_all_are_preserved", func(t *testing.T) {
		store := &feedbackEnumStore{rows: []*model.EnumConfigs{{FieldKey: "suggestion_type", ItemKey: "historical", CnValue: "历史类型", Active: false}}}
		service := &svc.ServiceContext{ModelStores: svc.ModelStores{EnumConfigsModel: store}}
		w := httptest.NewRecorder()
		ListEnumsHandler(service)(w, httptest.NewRequest(http.MethodGet, "/api/enums?entityType=feedback&keys=suggestion_type&showAll=true", nil))
		var response types.EnumsResp
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if !store.showAll || len(response.Data["suggestion_type"]) != 1 || response.Data["suggestion_type"][0].CnValue != "历史类型" || response.Data["suggestion_type"][0].IsActive {
			t.Fatalf("configured dictionary overwritten: %+v", response)
		}
	})
	for _, query := range []string{"entityType=feedback&keys=issue_type", "entityType=bug&keys=suggestion_type"} {
		t.Run("scoped_"+query, func(t *testing.T) {
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{EnumConfigsModel: &feedbackEnumStore{}}}
			w := httptest.NewRecorder()
			ListEnumsHandler(service)(w, httptest.NewRequest(http.MethodGet, "/api/enums?"+query, nil))
			var response types.EnumsResp
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Data["suggestion_type"]) != 0 {
				t.Fatalf("feedback options leaked: %+v", response)
			}
		})
	}
	t.Run("storage_failure_remains_an_error", func(t *testing.T) {
		service := &svc.ServiceContext{ModelStores: svc.ModelStores{EnumConfigsModel: &feedbackEnumStore{err: errors.New("storage unavailable")}}}
		w := httptest.NewRecorder()
		ListEnumsHandler(service)(w, httptest.NewRequest(http.MethodGet, "/api/enums?entityType=feedback&keys=suggestion_type", nil))
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d", w.Code)
		}
	})
}

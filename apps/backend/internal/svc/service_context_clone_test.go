package svc

import (
	"reflect"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"

	"gorm.io/gorm"
)

func TestServiceContextClonePreservesFieldsAndSharesLiveConfigSlot(t *testing.T) {
	if (*ServiceContext)(nil).Clone() != nil {
		t.Fatal("nil ServiceContext must clone to nil")
	}

	root := &ServiceContext{
		Config: config.Config{
			RequirementBusinessReadFromTable: config.RequirementBusinessReadFromOldTable,
		},
		ModelStores: ModelStores{
			MissionsModel: &model.MissionModel{},
		},
		SpaceRepo:            repo.NewSpaceRepository(&gorm.DB{}),
		WebhookRepo:          repo.NewWebhookRepository(&gorm.DB{}),
		KnowledgeMappingRepo: repo.NewKnowledgeMappingRepository(&gorm.DB{}),
		CommentRepo:          repo.NewCommentRepository(&gorm.DB{}),
		ActivityOutboxRepo:   repo.NewActivityOutboxRepository(&gorm.DB{}),
		FeedbackRepo:         repo.NewFeedbackRepository(&gorm.DB{}),
	}

	rootVal := reflect.ValueOf(root).Elem()
	rootType := rootVal.Type()
	pointerFieldCount := 0
	for i := 0; i < rootType.NumField(); i++ {
		field := rootType.Field(i)
		if !field.IsExported() {
			if field.Name != "liveConfig" && field.Name != "liveConfigRef" {
				t.Fatalf("unexpected unexported field %q on ServiceContext; review ServiceContext.Clone()", field.Name)
			}
			continue
		}
		fv := rootVal.Field(i)
		if field.Type.Kind() == reflect.Pointer {
			fv.Set(reflect.New(field.Type.Elem()))
			pointerFieldCount++
		}
	}
	if pointerFieldCount == 0 {
		t.Fatal("expected pointer fields on ServiceContext")
	}

	cloned := root.Clone()
	if cloned == nil || cloned == root {
		t.Fatal("Clone must return a distinct ServiceContext pointer")
	}
	if cloned.liveConfigRef != &root.liveConfig {
		t.Fatal("Clone must share root's liveConfig atomic slot via liveConfigRef")
	}
	nested := cloned.Clone()
	if nested == nil || nested == cloned || nested.liveConfigRef != &root.liveConfig {
		t.Fatal("nested Clone must continue sharing root's liveConfig atomic slot")
	}

	clonedVal := reflect.ValueOf(cloned).Elem()
	for i := 0; i < rootType.NumField(); i++ {
		field := rootType.Field(i)
		if !field.IsExported() {
			continue
		}
		got := clonedVal.Field(i)
		want := rootVal.Field(i)
		switch field.Type.Kind() {
		case reflect.Pointer:
			if got.Pointer() != want.Pointer() {
				t.Fatalf("Clone did not preserve pointer field %s", field.Name)
			}
		case reflect.Interface:
			if !want.IsNil() && got.IsNil() {
				t.Fatalf("Clone did not preserve interface field %s", field.Name)
			}
		}
	}
	if cloned.Config.RequirementBusinessReadFromTable != root.Config.RequirementBusinessReadFromTable {
		t.Fatal("Clone did not preserve startup Config snapshot")
	}
	if cloned.ModelStores.MissionsModel != root.ModelStores.MissionsModel {
		t.Fatal("Clone did not preserve ModelStores")
	}
}

func TestServiceContextCloneConcurrentLiveConfigUpdates(t *testing.T) {
	oldCfg := config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromOldTable}
	newCfg := config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromNewTable}
	root := &ServiceContext{Config: oldCfg}
	persistentClone := root.Clone()

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 200; j++ {
				txSvc := root.Clone()
				txSvc.DefaultDB = &gorm.DB{}
				_ = txSvc.ConfPtr().ReadsRequirementBusinessFromNewTable()
				nested := txSvc.Clone()
				_ = nested.Conf().ReadsRequirementBusinessFromNewTable()
			}
		}()
	}

	close(start)
	for i := 0; i < 200; i++ {
		if i%2 == 0 {
			root.SetLiveConfig(&newCfg)
		} else {
			root.SetLiveConfig(&oldCfg)
		}
	}
	root.SetLiveConfig(&newCfg)
	wg.Wait()

	if root.DefaultDB != nil {
		t.Fatal("clone mutation must not leak to root ServiceContext")
	}
	if !persistentClone.ConfPtr().ReadsRequirementBusinessFromNewTable() {
		t.Fatal("cloned ServiceContext must observe subsequent SetLiveConfig updates")
	}
	if root.Config.ReadsRequirementBusinessFromNewTable() {
		t.Fatal("startup Config snapshot must stay unchanged")
	}
}

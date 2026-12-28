package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestNormalizeVibeShareLegacyTopic(t *testing.T) {
	topic, warnings, err := normalizeVibeShareLegacyTopic(testLegacyTopic())
	if err != nil {
		t.Fatalf("normalizeVibeShareLegacyTopic() error = %v", err)
	}
	if topic.FunctionKey != "AIQC" {
		t.Fatalf("FunctionKey = %q, want AIQC", topic.FunctionKey)
	}
	if topic.ShareCategory != "ai_product" {
		t.Fatalf("ShareCategory = %q, want ai_product", topic.ShareCategory)
	}
	if topic.MaterialURL != "https://example.com/material" {
		t.Fatalf("MaterialURL = %q", topic.MaterialURL)
	}
	if topic.IsVisible {
		t.Fatal("hidden legacy topic must not be visible")
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want no pre-resolution warnings", warnings)
	}
}

func TestNormalizeVibeShareLegacyTopicRejectsMissingSourceID(t *testing.T) {
	topic := testLegacyTopic()
	topic.ID = ""
	if _, _, err := normalizeVibeShareLegacyTopic(topic); err == nil {
		t.Fatal("missing source id must fail")
	}
}

func TestImportVibeShareTopicsDryRunDoesNotRequireDatabase(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	})
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{})
	result, err := logic.ImportTopics(&types.VibeShareImportRequest{
		SpaceID: "00000000-0000-0000-0000-000000000001", Mode: "dry_run", Items: []types.VibeShareLegacyTopic{testLegacyTopic()},
	})
	if err != nil {
		t.Fatalf("ImportTopics() error = %v", err)
	}
	if result.Total != 1 || result.Failed != 1 || result.Items[0].Action != "failed" {
		t.Fatalf("unexpected dry-run result: %+v", result)
	}
}

func TestImportVibeShareTopicsRequiresManagedSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{})
	_, err := logic.ImportTopics(&types.VibeShareImportRequest{
		SpaceID: "00000000-0000-0000-0000-000000000001", Mode: "dry_run", Items: []types.VibeShareLegacyTopic{testLegacyTopic()},
	})
	if !errors.Is(err, ErrVibeShareForbidden) {
		t.Fatalf("error = %v, want ErrVibeShareForbidden", err)
	}
}

func TestImportVibeShareAuthorization(t *testing.T) {
	const space = "00000000-0000-0000-0000-000000000001"
	const other = "00000000-0000-0000-0000-000000000002"
	cases := []struct {
		name, target string
		permissions  map[string]interface{}
		assets       bool
		allowed      bool
	}{
		{"managed space", space, map[string]interface{}{"managed_space_ids": []string{space}}, false, true},
		{"different space", other, map[string]interface{}{"managed_space_ids": []string{space}}, false, false},
		{"member", space, map[string]interface{}{"authorized_space_ids": []string{space}}, false, false},
		{"wildcard", "*", map[string]interface{}{"managed_space_ids": []string{space}}, false, false},
		{"global assets", space, map[string]interface{}{"managed_space_ids": []string{space}}, true, false},
		{"system wildcard", "*", map[string]interface{}{"is_system_admin": true}, true, true},
		{"system space", space, map[string]interface{}{"is_system_admin": true}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, tc.permissions)
			l := NewVibeShareLogic(ctx, &svc.ServiceContext{})
			req := &types.VibeShareImportRequest{SpaceID: tc.target, Mode: "dry_run", Items: []types.VibeShareLegacyTopic{testLegacyTopic()}}
			if tc.assets {
				req.PeriodAssets = map[string]types.VibeShareLegacyPeriodAsset{"2026-09-01": {}}
			}
			result, err := l.ImportTopics(req)
			if tc.allowed {
				if err != nil || result == nil || result.Failed != 1 {
					t.Fatalf("result = %+v, error = %v", result, err)
				}
			} else if !errors.Is(err, ErrVibeShareForbidden) {
				t.Fatalf("error = %v, want forbidden", err)
			}
		})
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user")
	l := NewVibeShareLogic(ctx, &svc.ServiceContext{})
	if err := l.importPeriodAssets(nil, map[string]types.VibeShareLegacyPeriodAsset{"2026-09-01": {}}); !errors.Is(err, ErrVibeShareForbidden) {
		t.Fatalf("importPeriodAssets error = %v, want forbidden", err)
	}
}

func testLegacyTopic() types.VibeShareLegacyTopic {
	return types.VibeShareLegacyTopic{
		ID: "legacy-1", Title: "历史议题", Speaker: "@someone", SpeakerIDs: []string{"@someone"},
		Platform: "AI QC", Material: "https://example.com/fallback", MaterialURL: "https://example.com/material",
		Status: "hidden", ShareDate: "2026-09-01", ShareDuration: 20, ShareCategory: "新方向探索",
		SubmittedAt: "2026-09-01T09:00:00+08:00",
	}
}

/**
 * @file apps/backend/internal/logic/vibe_share_migration_test.go
 * @module VibeCoding 议题提报迁移测试
 * @description 校验 REQ-3486 迁移包含核心表、枚举约束及查询索引。
 * @owner Steve-Tools-FE
 */
package logic

import (
	"os"
	"strings"
	"testing"
)

func TestVibeShareMigrationContract(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_vibe_share.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(raw))
	for _, fragment := range []string{
		"create table if not exists public.vibe_share_topics",
		"submitted_at timestamptz null",
		"create table if not exists public.vibe_share_topic_users",
		"create table if not exists public.vibe_share_materials",
		"create table if not exists public.vibe_share_attachments",
		"create table if not exists public.vibe_share_sessions",
		"create table if not exists public.vibe_share_session_items",
		"create table if not exists public.vibe_share_session_docs",
		"create table if not exists public.vibe_share_copywriting",
		"size_bytes > 0 and size_bytes <= 52428800",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("migration missing %q", fragment)
		}
	}
}

func TestVibeShareImportMigrationContract(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_vibe_share_import.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(raw))
	for _, fragment := range []string{
		"add column if not exists legacy_source",
		"add column if not exists legacy_source_id",
		"add column if not exists legacy_payload",
		"uq_vibe_share_topics_legacy_source",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("import migration missing %q", fragment)
		}
	}
}

func TestVibeShareGlobalSpaceMigrationContract(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/migrate_vibe_share_global_space.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(raw))
	for _, fragment := range []string{
		"alter column space_id drop not null",
		"uq_vibe_share_sessions_global_no",
		"uq_vibe_share_sessions_global_date",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("global space migration missing %q", fragment)
		}
	}
}
func TestVibeSharePreUploadMigrationAllowsGlobalDrafts(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/migrate_vibe_share_attachments_pre_upload.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(raw))
	for _, fragment := range []string{
		"alter column space_id drop not null",
		"drop constraint if exists ck_vibe_share_attachment_pre_upload_scope",
		"or nullif(btrim(draft_key), '') is not null",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("pre-upload migration missing %q", fragment)
		}
	}
	if strings.Contains(sql, "space_id is not null") {
		t.Fatal("pre-upload migration must allow global drafts without a space_id")
	}
}

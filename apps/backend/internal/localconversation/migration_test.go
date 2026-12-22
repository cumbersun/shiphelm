/**
 * @file apps/backend/internal/localconversation/migration_test.go
 * @module backend/local-conversation
 * @description 校验 PostgreSQL migration 包含冻结五表、部分唯一索引、Event 幂等键与 90 天保留字段。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"os"
	"strings"
	"testing"
)

func TestMigrationContainsFrozenSchema(t *testing.T) {
	data, err := os.ReadFile("../../sql/migrations/add_local_cli_conversation_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(data))
	for _, fragment := range []string{
		"create table if not exists local_gateway_devices",
		"create table if not exists local_conversations",
		"create table if not exists local_conversation_messages",
		"create table if not exists local_conversation_runs",
		"create table if not exists local_conversation_run_events",
		"uq_local_gateway_devices_active_user",
		"uq_local_runs_one_active_per_conversation",
		"primary key (run_id, seq)",
		"interval '90 days'",
		"where status in ('dispatched', 'running', 'running_unconfirmed', 'stopping')",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("migration missing %q", fragment)
		}
	}
	if strings.Contains(sql, "topic") || strings.Contains(sql, "mongo") {
		t.Fatal("new migration must not reuse Topic/Mongo")
	}
}

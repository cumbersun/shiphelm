package logic

import (
	"os"
	"strings"
	"testing"
)

// TestBugSpaceIDMigration 守住 F7/F13 的迁移脚本：两份副本必须字节一致，
// 且关键语句一个都不能少。加列写成幂等（IF NOT EXISTS），DBA 重复执行不会失败。
func TestBugSpaceIDMigration(t *testing.T) {
	required := []string{
		"alter table public.bugs",
		"add column if not exists space_id uuid",
		// CONCURRENTLY 不是可选项：预发库就是生产库，普通 CREATE INDEX 持 SHARE 锁，
		// 会阻塞全表写入直到建完。改回普通建索引必须在这里失败。
		"create index concurrently if not exists idx_bugs_space_id",
		// lock_timeout 防的是锁队列雪崩：ALTER TABLE 等 ACCESS EXCLUSIVE 锁时，
		// 后续所有查询都会排在它后面，整张表对全站不可用。
		"set lock_timeout",
		"where deleted_at is null",
		"alter table public.enum_configs",
		"add column if not exists is_default boolean not null default false",
	}

	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/add_bug_space_id_and_enum_default.sql",
		"../../../../scripts/sql/V029__bug_space_id_and_enum_default.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read bug space_id migration %s: %v", path, err)
		}
		if canonical == nil {
			canonical = raw
		} else if string(canonical) != string(raw) {
			t.Errorf("migration %s differs from canonical script", path)
		}

		sqlText := strings.ToLower(string(raw))
		for _, fragment := range required {
			if !strings.Contains(sqlText, fragment) {
				t.Errorf("migration %s missing %q", path, fragment)
			}
		}

		// space_id 必须可空：存量 Bug 推不出空间时留 NULL，由读路径回退旧逻辑。
		// 写成 NOT NULL 会让加列在有数据的表上直接失败。
		if strings.Contains(sqlText, "space_id uuid not null") {
			t.Errorf("migration %s must keep bugs.space_id nullable", path)
		}

		// CONCURRENTLY 建索引不能包在事务块内。这份脚本靠 psql 逐条自动提交执行，
		// 若谁把它改成显式事务，索引那条会直接报错。
		if strings.Contains(sqlText, "begin;") || strings.Contains(sqlText, "commit;") {
			t.Errorf("migration %s must not wrap statements in an explicit transaction "+
				"(CREATE INDEX CONCURRENTLY forbids it)", path)
		}
	}
}

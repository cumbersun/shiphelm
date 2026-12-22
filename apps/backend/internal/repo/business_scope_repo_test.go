package repo_test

import (
	"testing"
)

func TestBusinessScopeRepo_GetAllBusinessIDs(t *testing.T) {
	// 依赖真实 Postgres；本仓库不固定提供集成测试环境，单测默认跳过。
	t.Skip("requires postgres connection")
}

func TestBusinessScopeRepo_GetAllSpaceIDs(t *testing.T) {
	t.Skip("requires postgres connection")
}

func TestBusinessScopeRepo_GetManagedSpaceIDs(t *testing.T) {
	t.Skip("requires postgres connection")
}

func TestBusinessScopeRepo_GetBusinessIDsBySpaceIDs(t *testing.T) {
	t.Skip("requires postgres connection")
}

func TestBusinessScopeRepo_GetBusinessIDsByUserID(t *testing.T) {
	t.Skip("requires postgres connection")
}

func TestBusinessScopeRepo_GetSpaceIDsByBusinessIDs(t *testing.T) {
	t.Skip("requires postgres connection")
}

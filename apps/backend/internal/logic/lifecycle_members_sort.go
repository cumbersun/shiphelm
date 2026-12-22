package logic

import (
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

func sortLifecycleProjectRoleGroups(groups []types.LifecycleProjectRoleGroup, roleSortOrders map[string]int64) {
	if len(groups) == 0 {
		return
	}
	sort.SliceStable(groups, func(i, j int) bool {
		oi := lifecycleRoleSortOrder(groups[i].RoleKey, roleSortOrders)
		oj := lifecycleRoleSortOrder(groups[j].RoleKey, roleSortOrders)
		if oi != oj {
			return oi < oj
		}
		return strings.Compare(groups[i].RoleKey, groups[j].RoleKey) < 0
	})
	for i := range groups {
		groups[i].Users = sortLifecycleProjectRoleUsers(groups[i].Users)
	}
}

func lifecycleRoleSortOrder(roleKey string, roleSortOrders map[string]int64) int64 {
	if roleSortOrders == nil {
		return 0
	}
	return roleSortOrders[roleKey]
}

func sortLifecycleProjectRoleUsers(users []types.LifecycleProjectRoleUser) []types.LifecycleProjectRoleUser {
	if len(users) <= 1 {
		return users
	}
	sort.SliceStable(users, func(i, j int) bool {
		if users[i].IsPrimary != users[j].IsPrimary {
			return users[i].IsPrimary
		}
		if users[i].JoinedAt != users[j].JoinedAt {
			return users[i].JoinedAt < users[j].JoinedAt
		}
		return strings.Compare(users[i].UserID, users[j].UserID) < 0
	})
	return users
}

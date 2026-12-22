package handler

import (
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/notifications"
)

// Keep the original internal identity for state keys, snapshots and old links.
// Only the HTTP boundary exposes the source UUID and a separate kind.
func notificationInternalID(id, kind string) (string, error) {
	if kind == "announcement" || (kind == "" && strings.HasPrefix(id, "announcement:")) {
		raw := strings.TrimPrefix(id, "announcement:")
		if isNonNilUUID(raw) {
			return "announcement:" + raw, nil
		}
		return "", errors.New("消息标识无效")
	}
	if kind == "activity" {
		if strings.HasPrefix(id, taskUrgeNotificationPrefix) || strings.HasPrefix(id, "announcement:") {
			return "", errors.New("消息类型无效")
		}
		return id, nil
	}
	if kind != "" && kind != "task_urge" {
		return "", errors.New("消息类型无效")
	}
	if kind == "task_urge" || strings.HasPrefix(id, taskUrgeNotificationPrefix) {
		raw := strings.TrimPrefix(id, taskUrgeNotificationPrefix)
		if !isNonNilUUID(raw) {
			return "", errors.New("消息标识无效")
		}
		return taskUrgeNotificationPrefix + raw, nil
	}
	return id, nil
}

func notificationPublicID(id string) (string, string) {
	if strings.HasPrefix(id, "announcement:") {
		return strings.TrimPrefix(id, "announcement:"), "announcement"
	}
	if strings.HasPrefix(id, taskUrgeNotificationPrefix) {
		return strings.TrimPrefix(id, taskUrgeNotificationPrefix), "task_urge"
	}
	return id, ""
}

func notificationPublicGroup(g notifications.Group) notifications.Group {
	if id, kind := notificationPublicID(g.ID); kind != "" {
		g.ID, g.Kind = id, kind
	}
	return g
}

func notificationPublicGroups(groups []notifications.Group) []notifications.Group {
	// Copy to keep stored snapshot members and state lookup keys unchanged.
	out := make([]notifications.Group, len(groups))
	for i, g := range groups {
		out[i] = notificationPublicGroup(g)
	}
	return out
}

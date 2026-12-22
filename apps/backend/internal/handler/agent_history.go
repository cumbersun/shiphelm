package handler

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func nextAgentVersion(current string) string {
	prefix := ""
	version := normalizedAgentVersion(current)
	if strings.HasPrefix(strings.ToLower(version), "v") {
		prefix, version = version[:1], version[1:]
	}
	parts := strings.Split(version, ".")
	if len(parts) == 2 {
		if _, majorErr := strconv.Atoi(parts[0]); majorErr == nil {
			if _, minorErr := strconv.Atoi(parts[1]); minorErr == nil {
				return prefix + version + ".1"
			}
		}
	}
	if len(parts) >= 2 {
		if patch, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			parts[len(parts)-1] = strconv.Itoa(patch + 1)
			return prefix + strings.Join(parts, ".")
		}
	}
	return prefix + version + ".1"
}

type agentChangeLogDTO struct {
	Version   string `json:"version"`
	Note      string `json:"note"`
	CreatedAt int64  `json:"createdAt"`
}

func agentChangeLogsFromExtra(raw string) []agentChangeLogDTO {
	var extra struct {
		ChangeLogs []agentChangeLogDTO `json:"change_logs"`
	}
	if json.Unmarshal([]byte(raw), &extra) != nil || extra.ChangeLogs == nil {
		return []agentChangeLogDTO{}
	}
	return extra.ChangeLogs
}

func appendAgentChangeLog(raw, version, note string, now time.Time) (string, error) {
	extra := map[string]json.RawMessage{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &extra); err != nil {
			return "", err
		}
	}
	if extra == nil {
		extra = map[string]json.RawMessage{}
	}
	logs := append([]agentChangeLogDTO{{Version: normalizedAgentVersion(version), Note: note, CreatedAt: now.Unix()}}, agentChangeLogsFromExtra(raw)...)
	body, err := json.Marshal(logs)
	if err != nil {
		return "", err
	}
	extra["change_logs"] = body
	body, err = json.Marshal(extra)
	return string(body), err
}

// Called inside the configuration transaction: lock the current row so concurrent
// saves append to the latest history, and failed writes roll history back too.
func saveAgentChange(tx *gorm.DB, id string, updates map[string]any, note string, skillChanged bool) error {
	var row agentRow
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&row).Error; err != nil {
		return err
	}
	extra := row.Extra
	contentChanged := skillChanged
	changed := skillChanged
	for key, value := range updates {
		var previous any
		switch key {
		case "name":
			previous = row.Name
		case "description":
			previous = row.Description
		case "instruction":
			previous = row.Instruction
		case "scene":
			previous = row.Scene
		case "scope_type":
			previous = row.ScopeType
		case "version":
			previous = row.Version
		case "extra":
			previous = agentOverviewFromExtra(row.Extra)
			value = agentOverviewFromExtra(value.(string))
		}
		if !reflect.DeepEqual(previous, value) {
			changed = true
			if key != "scope_type" && key != "version" {
				contentChanged = true
			}
		}
	}
	if !changed {
		return nil
	}
	if requested, ok := updates["extra"].(string); ok {
		var err error
		extra, err = encodeAgentExtra(extra, agentOverviewFromExtra(requested))
		if err != nil {
			return err
		}
	}
	version := row.Version
	if requested, ok := updates["version"].(string); ok {
		version = requested
	} else if contentChanged {
		version = nextAgentVersion(row.Version)
		updates["version"] = version
	}
	extra, err := appendAgentChangeLog(extra, version, note, time.Now())
	if err != nil {
		return err
	}
	updates["extra"] = extra
	return tx.Model(&agentRow{}).Where("id = ?", id).Updates(updates).Error
}

// Linked private Agents display the platform Agent's history while retaining the link.
func linkedAgentDisplayExtra(existing, source string) string {
	extra, err := encodeAgentExtra(existing, agentOverviewFromExtra(source))
	if err != nil {
		return existing
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal([]byte(extra), &payload) != nil {
		return existing
	}
	logs, _ := json.Marshal(agentChangeLogsFromExtra(source))
	payload["change_logs"] = logs
	body, err := json.Marshal(payload)
	if err != nil {
		return existing
	}
	return string(body)
}

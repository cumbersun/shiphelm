// @owner Jory — Agent MCP query and audited action contracts.
package logic

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 需求列表的深度翻页游标（REQ-3732 8.2 / D15）。
//
// 为什么是 cursor 而不是 page：列表按 updated_at DESC 排序，而需求随时在被改。
// 用 page/offset 翻到第 3 页时，第 1 页有人动了一条需求，它会跳到最前面，
// 把后面所有行整体后移——你就会**重复看到一条、漏掉另一条**。
// 做 Q3 全量汇总恰恰最怕这个：漏的那条不会有任何提示。
// 游标锚在"上一页最后一行的 (updated_at, id)"上，插入和更新都不会让它错位。
//
// 编码成不透明的 base64：调用方不该去解析、更不该手工构造它。

const agentRequirementListCursorVersion = 2

type agentRequirementListCursor struct {
	Version int `json:"v"`
	// UpdatedAt retains database precision; the display timestamp may omit subseconds.
	UpdatedAt string `json:"u"`
	// ID 上一页最后一行的需求 id，用来在 updated_at 完全相同时继续切分。
	ID string `json:"id"`
}

func encodeAgentRequirementListCursor(updatedAt time.Time, id string) string {
	payload, err := json.Marshal(agentRequirementListCursor{
		Version:   agentRequirementListCursorVersion,
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
		ID:        strings.TrimSpace(id),
	})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(payload)
}

func decodeAgentRequirementListCursor(raw string) (*agentRequirementListCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: cursor is not a valid token, pass back the next_cursor returned by the previous call unchanged", ErrAgentValidation)
	}
	var cursor agentRequirementListCursor
	if err := json.Unmarshal(payload, &cursor); err != nil {
		return nil, fmt.Errorf("%w: cursor is not a valid token, pass back the next_cursor returned by the previous call unchanged", ErrAgentValidation)
	}
	if cursor.Version != agentRequirementListCursorVersion {
		return nil, fmt.Errorf("%w: cursor version is no longer supported, start the listing again without a cursor", ErrAgentValidation)
	}
	if strings.TrimSpace(cursor.ID) == "" || strings.TrimSpace(cursor.UpdatedAt) == "" {
		return nil, fmt.Errorf("%w: cursor is incomplete, start the listing again without a cursor", ErrAgentValidation)
	}
	if _, err := cursor.Time(); err != nil {
		return nil, err
	}
	return &cursor, nil
}

// Time 游标里的 updated_at 解析成时间，供 SQL 比较用。
func (c *agentRequirementListCursor) Time() (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(c.UpdatedAt))
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: cursor timestamp is invalid, start the listing again without a cursor", ErrAgentValidation)
	}
	return parsed, nil
}

// after 判断某一行是否排在游标之后（即属于"下一页"）。
// 排序是 updated_at DESC, id ASC，所以"之后"= 更旧，或同一时刻但 id 更大。
func (c *agentRequirementListCursor) after(updatedAt string, id string) bool {
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(updatedAt))
	anchor, anchorErr := c.Time()
	if err != nil || anchorErr != nil {
		return false
	}
	if !at.Equal(anchor) {
		return at.Before(anchor)
	}
	return strings.TrimSpace(id) > c.ID
}

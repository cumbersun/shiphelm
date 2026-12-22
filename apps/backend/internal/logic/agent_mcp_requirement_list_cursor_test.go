package logic

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

func TestRequirementListCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 9, 15, 10, 30, 0, 123456000, time.UTC)
	token := encodeAgentRequirementListCursor(at, "req-1")
	if token == "" {
		t.Fatal("编码失败")
	}
	if strings.Contains(token, "req-1") {
		t.Fatal("游标应当是不透明的，不该把 id 明文暴露在外")
	}
	decoded, err := decodeAgentRequirementListCursor(token)
	if err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if decoded.ID != "req-1" {
		t.Fatalf("id 丢了：%+v", decoded)
	}
	parsed, err := decoded.Time()
	if err != nil {
		t.Fatalf("时间解析失败：%v", err)
	}
	if !parsed.Equal(at) {
		t.Fatalf("时间对不上：%v vs %v", parsed, at)
	}
}

func TestRequirementListCursorRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"not-base64!!", "YWJj", "===="} {
		if _, err := decodeAgentRequirementListCursor(raw); err == nil {
			t.Fatalf("坏游标 %q 应当报错而不是被当成空", raw)
		} else if !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("坏游标应归类为入参错误，实际 %v", err)
		}
	}
	// 空串表示"从头开始"，不是错误。
	cursor, err := decodeAgentRequirementListCursor("")
	if err != nil || cursor != nil {
		t.Fatalf("空游标应表示从头开始，实际 cursor=%v err=%v", cursor, err)
	}
}

// TestRequirementListCursorAfterMatchesSortOrder 游标的"之后"必须与排序一致。
// 排序是 updated_at DESC, id ASC。
func TestRequirementListCursorAfterMatchesSortOrder(t *testing.T) {
	at := time.Date(2026, 9, 15, 10, 30, 0, 0, time.UTC)
	cursor, err := decodeAgentRequirementListCursor(encodeAgentRequirementListCursor(at, "req-5"))
	if err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	older := types.FormatTime(at.Add(-time.Minute))
	newer := types.FormatTime(at.Add(time.Minute))
	same := types.FormatTime(at)

	if !cursor.after(older, "req-1") {
		t.Fatal("更旧的行应当排在游标之后")
	}
	if cursor.after(newer, "req-9") {
		t.Fatal("更新的行是上一页的内容，不该再出现")
	}
	if !cursor.after(same, "req-6") {
		t.Fatal("同一时刻、id 更大的行应当排在游标之后")
	}
	if cursor.after(same, "req-4") {
		t.Fatal("同一时刻、id 更小的行属于上一页")
	}
	if cursor.after(same, "req-5") {
		t.Fatal("游标行本身不该重复出现")
	}
}

// TestRequirementListDateErrorCarriesExample 日期格式报错必须带样例。
// 只说 "must be a valid ISO date" 时模型会继续猜格式，这条测试钉住样例存在。
func TestRequirementListDateErrorCarriesExample(t *testing.T) {
	bad := "2026/07/01"
	_, err := normalizeOptionalAgentRequirementListDate(&bad, "completed_at_from")
	if err == nil {
		t.Fatal("2026/07/01 不是合法格式，应当报错")
	}
	if !strings.Contains(err.Error(), "2026-07-01") {
		t.Fatalf("报错信息里必须带格式样例，实际：%v", err)
	}
	if !strings.Contains(err.Error(), "completed_at_from") {
		t.Fatalf("报错信息里必须点名是哪个字段，实际：%v", err)
	}
}

func TestRequirementListCursorRejectsOldPrecision(t *testing.T) {
	payload, _ := json.Marshal(agentRequirementListCursor{Version: 1, UpdatedAt: "2026-11-07T00:00:00Z", ID: "req-1"})
	_, err := decodeAgentRequirementListCursor(base64.RawURLEncoding.EncodeToString(payload))
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "start the listing again") {
		t.Fatal("old truncated cursor must explicitly request a restart", err)
	}
}

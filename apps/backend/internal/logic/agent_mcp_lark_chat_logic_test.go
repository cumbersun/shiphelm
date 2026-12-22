package logic

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// 四个动作各自缺什么参数，是模型最容易搞错的地方。校验必须在**发确认票之前**
// 一次性判完——走到一半才报错时，确认票已经发过了，用户点了确认却什么都没发生。
func TestDecodeAgentLarkChatSaveArgumentsValidatesPerAction(t *testing.T) {
	enc := func(m map[string]any) json.RawMessage {
		b, _ := json.Marshal(m)
		return b
	}
	cases := []struct {
		name    string
		payload map[string]any
		wantErr bool
	}{
		{"建群：只要对象", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "create"}, false},
		{"建群：可以带群名", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "create", "name": "群"}, false},
		{"绑定：要给 chat", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "bind", "chat": "某群"}, false},
		{"绑定：没给 chat 要拒", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "bind"}, true},
		{"换绑：没给 chat 要拒", map[string]any{"object_type": "project", "object_id": "PRJ-1", "action": "rebind"}, true},
		{"解绑：只要对象", map[string]any{"object_type": "project", "object_id": "PRJ-1", "action": "unbind"}, false},
		// 反向拦截：动作选错时静默忽略多余参数，会让模型以为自己绑成功了。
		{"建群却给了 chat：要拒", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "create", "chat": "某群"}, true},
		{"解绑却给了 chat：要拒", map[string]any{"object_type": "project", "object_id": "PRJ-1", "action": "unbind", "chat": "某群"}, true},
		{"绑定却给了 name：要拒", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "bind", "chat": "某群", "name": "改名"}, true},
		{"动作不认识：要拒", map[string]any{"object_type": "requirement", "object_id": "REQ-188", "action": "dissolve"}, true},
		{"没给对象：要拒", map[string]any{"object_type": "requirement", "action": "create"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeAgentLarkChatSaveArguments(enc(tc.payload))
			if tc.wantErr && !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("应拒但没拒，err=%v", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("应放行却被拒: %v", err)
			}
		})
	}
}

// 空 arguments 要报清楚的校验错，不能 panic、也不能当成一次空操作放行。
func TestDecodeAgentLarkChatSaveArgumentsRejectsEmpty(t *testing.T) {
	if _, err := decodeAgentLarkChatSaveArguments(nil); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("空入参 err=%v", err)
	}
	if _, err := decodeAgentLarkChatSaveArguments(json.RawMessage(`"not an object"`)); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("非对象入参 err=%v", err)
	}
}

// object_type 只认需求与项目；写错时要在解析对象之前就拒，不然会拿一个 REQ 编号
// 去项目表里查，报出来的错跟真实原因对不上。
func TestResolveAgentLarkChatObjectRejectsUnknownType(t *testing.T) {
	l := &AgentMCPLogic{}

	if _, _, err := l.resolveAgentLarkChatObject("bug", "BUG-1"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("未知类型 err=%v", err)
	}
	if _, _, err := l.resolveAgentLarkChatObject("", "REQ-1"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("空类型 err=%v", err)
	}
}

// 群名解析成多个同名时，必须把候选如实回出去让用户挑。
// 替用户挑第一个 = 把一条需求绑到别人的群里，事后没人看得出来。
func TestAgentLarkChatAmbiguousErrorListsCandidates(t *testing.T) {
	err := newAgentLarkChatAmbiguousError("周会群", []types.AgentLarkChatCandidate{
		{ChatID: "oc_1", Name: "周会群"},
		{ChatID: "oc_2", Name: "周会群"},
	})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("应是校验错: %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"oc_1", "oc_2", "周会群"} {
		if !contains(msg, want) {
			t.Fatalf("候选没列全，缺 %q: %s", want, msg)
		}
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

// change_records 必须序列化成**数组**，不能是 null。
//
// 它的 json tag 没有 omitempty：不设 ChangeRecords 就是 nil，序列化成 `null`，
// 而 agent-mcp 的 toBackendWriteToolResult 要求 ok=true 的信封里它是数组，
// 否则整封判为 malformed → 调用方收到 DELIVERY_STATUS_UNKNOWN，而写入其实已经生效。
// 2026-09-22 test 写侧 e2e 撞上：bind/rebind/unbind/create 四个动作全成功却条条回报失败。
func TestAgentActionResponseChangeRecordsSerializeAsArray(t *testing.T) {
	nilRecords, err := json.Marshal(types.AgentActionResponse{OK: true})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(nilRecords), `"change_records":null`) {
		t.Fatalf("前提变了：nil 现在不再序列化成 null，这条守卫要重写: %s", nilRecords)
	}

	empty, err := json.Marshal(types.AgentActionResponse{OK: true, ChangeRecords: []types.AgentChangeRecord{}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(empty), `"change_records":[]`) {
		t.Fatalf("设成空切片时必须是 []: %s", empty)
	}
}

// 源码守卫：SaveLarkChat 的成功返回必须带上 ChangeRecords。
// 这条路径要进事务、要打飞书，单测跑不到；撤掉即红。
func TestSaveLarkChatSetsChangeRecords(t *testing.T) {
	source, err := os.ReadFile("agent_mcp_lark_chat_logic.go")
	if err != nil {
		t.Fatalf("读源码失败: %v", err)
	}
	if !strings.Contains(string(source), "ChangeRecords: changeRecords") {
		t.Fatal("SaveLarkChat 的成功返回没带 ChangeRecords——信封会被判 malformed，写入生效却回报失败")
	}
	// 换绑/解绑要看得出"从哪换到哪"，所以记的是 before→after，不是只记当前值。
	if !strings.Contains(string(source), `Field: "lark_chat.chat_id", Before: beforeChatID, After: afterChatID`) {
		t.Fatal("change_records 没记 before→after，换绑时用户看不出原来绑的是哪个群")
	}
}

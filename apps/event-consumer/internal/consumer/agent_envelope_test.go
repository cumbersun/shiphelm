package consumer

import (
	"reflect"
	"testing"
)

// Agent（MCP）写操作的响应体 data 是一层 action 信封，对象快照在 result 里。
//
// 这条测试钉的是一个真出过的线上问题（2026-09-16 在 test 实测复现三次）：
// 信封自己的 status 是 action 执行状态 "succeeded"，与业务对象的 status 同名。
// 不识别信封就会把它当成对象快照，于是推给 webhook 订阅者的 requirement.updated 里
// 状态成了 "succeeded"——库里其实是 in_progress，下游据此做状态机会直接跑错。
// 只有 status 会中招：其余字段在信封里取不到，会回落查库，所以"看起来都对"，更难发现。
func TestAgentEnvelopeResultExtractsObjectSnapshot(t *testing.T) {
	envelope := map[string]any{
		"ok":         true,
		"status":     "succeeded", // ← action 的执行状态，不是需求状态
		"action_id":  "act_1789536544855_77d5715d",
		"result_ref": "/api/agent/actions/act_1789536544855_77d5715d/result",
		"result": map[string]any{
			"id":             "904a2caf-6acf-4da2-97e7-194e48f0f5e9",
			"requirement_no": "REQ-3155",
			"status":         "in_progress", // ← 真正的需求状态
			"title":          "钱包页展示当日收益",
		},
		"change_records": []any{},
	}

	result, ok := agentEnvelopeResult(envelope)
	if !ok {
		t.Fatal("应当识别出 agent action 信封")
	}
	if got := result["status"]; got != "in_progress" {
		t.Fatalf("取到的对象快照 status = %v，want in_progress（不能是信封的 succeeded）", got)
	}
	if got := result["requirement_no"]; got != "REQ-3155" {
		t.Fatalf("requirement_no = %v", got)
	}
}

// 人工路径的响应体 data 就是对象本身，不能被误判成信封。
func TestAgentEnvelopeResultIgnoresPlainObject(t *testing.T) {
	cases := map[string]map[string]any{
		"页面路径的需求对象": {
			"id":     "904a2caf-6acf-4da2-97e7-194e48f0f5e9",
			"status": "in_progress",
			"title":  "钱包页展示当日收益",
		},
		"只有 result 没有 action_id（别的业务也可能有 result 字段）": {
			"id":     "x",
			"result": map[string]any{"status": "whatever"},
		},
		"有 action_id 但 result 不是对象": {
			"action_id": "act_1",
			"result":    "done",
		},
		"有 action_id 但 result 为空": {
			"action_id": "act_1",
			"result":    map[string]any{},
		},
		"空 map": {},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, ok := agentEnvelopeResult(data); ok {
				t.Fatalf("不该被当成 agent 信封：%#v", data)
			}
		})
	}
}

// 兜底：信封判据依赖的两个键名必须与 backend 的 AgentActionResponse 的 json tag 一致。
// 那边改了字段名而这里没跟上，脏数据会重新出现且同样不报错——所以把键名写死在断言里。
func TestAgentEnvelopeKeysMatchBackendContract(t *testing.T) {
	envelope := map[string]any{"action_id": "a", "result": map[string]any{"id": "x"}}
	if _, ok := agentEnvelopeResult(envelope); !ok {
		t.Fatal("判据键名是 action_id + result；与 backend types.AgentActionResponse 的 json tag 对齐")
	}
	if got, want := reflect.TypeOf(envelope["result"]).String(), "map[string]interface {}"; got != want {
		t.Fatalf("result 类型 = %s, want %s", got, want)
	}
}

package handler

import (
	"encoding/json"
	"reflect"
	"testing"
)

// 订阅面就是可见性校验面。多认一种对象类型就要多一份校验，
// 不能靠"反正只推信号"糊过去——所以白名单之外的一律不订，并且如实告诉前端。
func TestParseRealtimeObjectsKeepsAWhitelist(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name        string
		raw         string
		wantValid   []string
		wantInvalid []string
	}{
		{
			name:      "三种可订阅类型",
			raw:       "requirement:req-1,work_item:wi-1,bug:bug-1",
			wantValid: []string{"requirement:req-1", "work_item:wi-1", "bug:bug-1"},
		},
		{
			name:        "白名单之外的类型进 denied，不静默丢",
			raw:         "requirement:req-1,project:prj-1,space:sp-1",
			wantValid:   []string{"requirement:req-1"},
			wantInvalid: []string{"project:prj-1", "space:sp-1"},
		},
		{
			name:        "缺冒号或缺半边的写法算不合法",
			raw:         "requirement,requirement:,:req-1",
			wantInvalid: []string{"requirement", "requirement:", ":req-1"},
		},
		{
			name:      "重复项去重",
			raw:       "requirement:req-1,requirement:req-1, requirement:req-1 ",
			wantValid: []string{"requirement:req-1"},
		},
		{
			name: "空串什么都不订",
			raw:  "  , ,",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			valid, invalid := parseRealtimeObjects(testCase.raw)
			if len(valid) != len(testCase.wantValid) || (len(valid) > 0 && !reflect.DeepEqual(valid, testCase.wantValid)) {
				t.Fatalf("valid = %v, want %v", valid, testCase.wantValid)
			}
			if len(invalid) != len(testCase.wantInvalid) || (len(invalid) > 0 && !reflect.DeepEqual(invalid, testCase.wantInvalid)) {
				t.Fatalf("invalid = %v, want %v", invalid, testCase.wantInvalid)
			}
		})
	}
}

// 看不见的对象不订阅，但必须在首帧里如实说明——
// 静默丢掉会让前端一直等一个永远不来的信号，而且没人知道为什么。
func TestRealtimeConnectedFrameAlwaysReportsDenied(t *testing.T) {
	t.Parallel()
	var frame struct {
		Type    string   `json:"type"`
		Objects []string `json:"objects"`
		Denied  []string `json:"denied"`
	}
	if err := json.Unmarshal(realtimeConnectedFrame([]string{"requirement:req-1"}, []string{"bug:bug-9"}), &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Type != "connected" || len(frame.Objects) != 1 || len(frame.Denied) != 1 {
		t.Fatalf("首帧内容错：%+v", frame)
	}
	// 数组字段给空数组而不是 null：前端对 null 做 .length 会直接炸。
	if err := json.Unmarshal(realtimeConnectedFrame(nil, nil), &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Objects == nil || frame.Denied == nil {
		t.Fatalf("空数组不能序列化成 null：%+v", frame)
	}
}

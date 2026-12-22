package workflowexecution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPublicationChanges(t *testing.T) {
	before := json.RawMessage(`{"nodes":[{"id":"a","name":"检索","instruction":"旧规则"},{"id":"b","name":"删除节点"}],"edges":[]}`)
	after := json.RawMessage(`{"nodes":[{"id":"a","name":"检索","instruction":"新规则"},{"id":"c","name":"新增节点"}],"edges":[{"source":"a","target":"c"}]}`)
	changes := publicationChanges(before, after)
	if len(changes) != 4 {
		t.Fatalf("expected instruction/add/remove/edges diff: %+v", changes)
	}
	if len(publicationChanges(after, after)) != 0 {
		t.Fatal("identical graph has changes")
	}
}

func TestPublicationChangesReadableValues(t *testing.T) {
	before := json.RawMessage(`{"nodes":[{"id":"a","name":"检索","conversationPolicy":null,"stepGate":{"allowEmptyDocuments":false},"instruction":"FILE"}],"edges":[]}`)
	after := json.RawMessage(`{"nodes":[{"id":"a","name":"检索","conversationPolicy":{"allowMultiple":true},"stepGate":{"allowEmptyDocuments":true},"instruction":"TEXT"}],"edges":[]}`)
	changes := publicationChanges(before, after)
	fields := map[string]PublicationChange{}
	for _, c := range changes {
		fields[c.Field] = c
	}
	if c := fields["会话策略"]; c.Before != "未配置" || c.After != "允许多个会话：是" {
		t.Fatalf("policy not readable: %+v", changes)
	}
	if c := fields["确认与重新处理规则"]; c.After != "无文档时允许跳过：是" {
		t.Fatalf("gate not readable: %+v", c)
	}
	if c := fields["节点指令"]; c.After != "TEXT" {
		t.Fatal("literal instructions must not be translated")
	}
}

func TestPublicationChangesReadableNodesAndEdges(t *testing.T) {
	before := json.RawMessage(`{"nodes":[{"id":"a","name":"检索"}],"edges":[]}`)
	after := json.RawMessage(`{"nodes":[{"id":"a","name":"检索"},{"id":"b","name":"生成","type":"agent","outputs":[{"type":"FILE","required":true,"name":"方案"}]}],"edges":[{"source":"a","target":"b"}]}`)
	changes := publicationChanges(before, after)
	if len(changes) != 2 {
		t.Fatalf("unexpected changes %+v", changes)
	}
	if !strings.Contains(changes[0].After, "类型：执行节点") || !strings.Contains(changes[0].After, "必须交付：是") || strings.Contains(changes[0].After, `"outputs"`) {
		t.Fatalf("raw node: %+v", changes[0])
	}
	if changes[1].After != "检索 → 生成" {
		t.Fatalf("raw edge: %+v", changes[1])
	}
	unknown := publicationChanges(before, json.RawMessage(`{"nodes":[{"id":"a","name":"检索","futureSetting":{"internalKey":true}}],"edges":[]}`))
	if unknown[0].Field == "futureSetting" || strings.Contains(unknown[0].After, "internalKey") {
		t.Fatalf("internal key leaked: %+v", unknown)
	}
}

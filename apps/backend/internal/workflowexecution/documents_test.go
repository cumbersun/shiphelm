package workflowexecution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentGraphAndResult(t *testing.T) {
	raw := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","type":"MARKDOWN","name":"方案","required":true,"instructions":"编写需求方案"},{"id":"html","type":"HTML","name":"原型"}]}],"edges":[]}`)
	nodes, err := ParseGraph(raw)
	if err != nil {
		t.Fatal(err)
	}
	text := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"prd","type":"MARKDOWN","content":"# 方案"}]}` + "\n```"
	docs, status := ParseDocumentResult(text, "i", "s", 1, nodes[0].Outputs)
	if status != "SUCCEEDED" || docs[0].Content != "# 方案" {
		t.Fatal(status, docs)
	}
	for _, bad := range []string{strings.ReplaceAll(text, `"prd"`, `"unknown"`), strings.ReplaceAll(text, `"MARKDOWN"`, `"HTML"`), strings.ReplaceAll(text, `"# 方案"`, `" "`), strings.ReplaceAll(text, `"inputRevision":1`, `"inputRevision":2`), text + "\n" + text} {
		if _, status = ParseDocumentResult(bad, "i", "s", 1, nodes[0].Outputs); status != "FAILED" {
			t.Fatal("invalid document accepted", bad, status)
		}
	}
	if _, status = ParseDocumentResult("普通对话", "i", "s", 1, nodes[0].Outputs); status != "NO_OUTPUT" {
		t.Fatal(status)
	}
	for _, kind := range []string{"JSON", "LINK"} {
		if _, err := ParseGraph(json.RawMessage(strings.ReplaceAll(string(raw), "MARKDOWN", kind))); err == nil {
			t.Fatal("unsupported type accepted", kind)
		}
	}
	if _, err := ParseGraph(json.RawMessage(strings.ReplaceAll(string(raw), `"type":"MARKDOWN"`, `"type":"MARKDOWN","delivery":"MATERIALS"`))); err != nil {
		t.Fatal("materials graph rejected", err)
	}
}

func TestMaterialsResultContract(t *testing.T) {
	declarations := []OutputDeclaration{{ID: "docs", Type: "MARKDOWN", Delivery: "MATERIALS"}}
	wrap := func(payload string) string {
		return "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[` + payload + `]}` + "\n```"
	}
	valid := `{"outputId":"docs","type":"MARKDOWN","materials":[{"title":"方案","localFileRef":{"relativePath":"docs/plan.md","evidence":{"kind":"reply_link"}}}]}`
	if _, status := ParseDocumentResult(wrap(valid), "i", "s", 1, declarations); status != "SUCCEEDED" {
		t.Fatal(status)
	}
	for _, bad := range []string{
		strings.ReplaceAll(valid, "docs/plan.md", "../plan.md"), strings.ReplaceAll(valid, "docs/plan.md", "/tmp/plan.md"),
		strings.ReplaceAll(valid, "reply_link", "fake"), strings.Replace(valid, `"materials":`, `"content":"body","materials":`, 1),
		`{"outputId":"docs","type":"MARKDOWN","content":"inline"}`,
	} {
		if _, status := ParseDocumentResult(wrap(bad), "i", "s", 1, declarations); status != "FAILED" {
			t.Fatal("accepted invalid materials", bad, status)
		}
	}
}

func TestRejectedFileResultExplainsPinnedInlineDelivery(t *testing.T) {
	// Shape of the failed 2026-10-19 Run, with task identities anonymized.
	text := "```workflow-result\n" + `{"inputRevision":1,"instanceId":"i","outputs":[{"outputId":"text","name":"当前节点输出","title":"需求列表","type":"MARKDOWN","delivery":"MATERIALS","materials":[{"title":"需求列表","localFileRef":"requirements.md"}]}],"schemaVersion":1,"stepId":"s"}` + "\n```"
	declarations := []OutputDeclaration{{ID: "text", Name: "当前节点输出", Type: "MARKDOWN", Required: true}}
	if _, status := ParseDocumentResult(text, "i", "s", 1, declarations); status != "FAILED" {
		t.Fatal(status)
	}
	if reason := DocumentResultFailureReason(text, declarations); !strings.Contains(reason, "INLINE") || !strings.Contains(reason, "MATERIALS") {
		t.Fatal(reason)
	}
	declarations[0].Delivery = "MATERIALS"
	if reason := DocumentResultFailureReason(text, declarations); !strings.Contains(reason, "localFileRef") {
		t.Fatal(reason)
	}
}

func TestFileMaterialsPublishedGraphAndResult(t *testing.T) {
	nodes, err := ParseGraph(json.RawMessage(`{"nodes":[{"id":"a","type":"agent","instruction":"生成 HTML 文件","outputs":[{"id":"docs","type":"FILE","name":"资料","delivery":"MATERIALS","required":true}]}],"edges":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	text := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"docs","type":"FILE","materials":[{"title":"资料","localFileRef":{"relativePath":"docs/context.html","evidence":{"kind":"reply_link"}}}]}]}` + "\n```"
	docs, status := ParseDocumentResult(text, "i", "s", 1, nodes[0].Outputs)
	if status != "SUCCEEDED" || len(docs) != 1 {
		t.Fatal(status, docs)
	}
}

func TestLegacyDocumentSnapshotAcceptsFileMaterials(t *testing.T) {
	for _, kind := range []string{"TEXT", "MARKDOWN", "HTML", "FILE"} {
		for _, delivery := range []string{"", "INLINE", "MATERIALS"} {
			declarations := []OutputDeclaration{{ID: "docs", Type: kind, Delivery: delivery}}
			text := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"docs","type":"FILE","materials":[{"title":"方案","localFileRef":{"relativePath":"docs/plan.md","evidence":{"kind":"reply_link"}}},{"title":"原型","localFileRef":{"relativePath":"docs/plan.html","evidence":{"kind":"reply_link"}}}]}]}` + "\n```"
			docs, status := ParseDocumentResult(text, "i", "s", 1, declarations)
			if status != "SUCCEEDED" || len(docs[0].Materials) != 2 {
				t.Fatalf("%s/%s: %s", kind, delivery, status)
			}
			for _, bad := range []string{strings.ReplaceAll(text, `"docs"`, `"unknown"`), strings.ReplaceAll(text, "docs/plan.html", "../plan.html")} {
				if _, status := ParseDocumentResult(bad, "i", "s", 1, declarations); status != "FAILED" {
					t.Fatal("invalid reference accepted")
				}
			}
		}
	}
}

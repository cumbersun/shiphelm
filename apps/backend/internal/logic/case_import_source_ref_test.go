package logic

import (
	"strings"
	"testing"
)

// 建批次前的 source_ref 校验：整篇 Markdown 误入 source_ref 时同步 400（而不是 PG varchar(500) 超长变 500）；
// MEEGLE 必须能提取 set_id，QCINFRA 只要求单行链接 / docKey。
func TestCaseImportValidateSourceRef(t *testing.T) {
	md := "# REQ-3882 / SOC-519 测试用例集\n\n来源：[后端设计](20261030-话题聚合拆表与多对多)\n\n### TC-001 标题\n- 优先级：P0\n"
	cases := []struct {
		name, source, ref string
		wantErr           bool
	}{
		{"meegle set_id", "MEEGLE", "24821244", false},
		{"meegle detail link", "MEEGLE", "https://project.larksuite.com/gate/testcase/detail/24821244?x=1", false},
		{"meegle: markdown body", "MEEGLE", md, true},
		{"meegle: link without set_id", "MEEGLE", "https://project.larksuite.com/gate/testcase/detail/abc", true},
		{"meegle: plain words", "MEEGLE", "meegle detail 用例集", true},
		{"qcinfra link", "QCINFRA", "https://one.gateio.tech/api/v1/case-mindmap/MM-xxx", false},
		{"qcinfra bare docKey", "QCINFRA", "MM-abc-用例", false},
		{"qcinfra: markdown body", "QCINFRA", md, true},
		{"qcinfra: over 500 chars", "QCINFRA", "https://one.gateio.tech/" + strings.Repeat("a", 500), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cerr := caseImportValidateSourceRef(tc.source, tc.ref)
			if (cerr != nil) != tc.wantErr {
				t.Fatalf("source=%s ref=%.40q: err=%v, want err=%v", tc.source, tc.ref, cerr, tc.wantErr)
			}
			if cerr != nil && (cerr.Status != 400 || cerr.Code != "CASE_INVALID_PARAM") {
				t.Fatalf("want 400 CASE_INVALID_PARAM, got %d %s", cerr.Status, cerr.Code)
			}
		})
	}
}

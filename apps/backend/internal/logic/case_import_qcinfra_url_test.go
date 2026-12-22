package logic

import "testing"

// 回归：qc-infra 永久链接是脑图页（返回 HTML），用例 JSON 在其下 /cases；
// 直接 GET 永久链接会拿到 HTML 并报「无法识别的用例格式」。
func TestCaseImportQcInfraCasesURL(t *testing.T) {
	const base = "https://one.gateio.tech"
	const encodedKey = "MM-Web_%E7%AB%AF%E8%82%A1%E7%A5%A8_CFD_K_%E7%BA%BF%E5%A2%9E%E5%8A%A0%E5%9F%BA%E7%A1%80%E7%89%88%E5%85%A5%E5%8F%A3_RDJ_1068-ui-20261023174757-b15d"
	const decodedKey = "MM-Web_端股票_CFD_K_线增加基础版入口_RDJ_1068-ui-20261023174757-b15d"
	want := base + "/api/v1/case-mindmap/" + encodedKey + "/cases"

	cases := []struct{ name, ref, want string }{
		{"编码永久链接", base + "/api/v1/case-mindmap/" + encodedKey, want},
		{"浏览器地址栏复制的解码链接", base + "/api/v1/case-mindmap/" + decodedKey, want},
		{"带尾斜杠", base + "/api/v1/case-mindmap/" + encodedKey + "/", want},
		{"带 query 与 fragment", base + "/api/v1/case-mindmap/" + encodedKey + "?tab=review#top", want},
		{"已是 /cases 端点", want, want},
		{"裸 docKey", decodedKey, want},
		{"无 scheme 的路径", "/api/v1/case-mindmap/" + encodedKey, want},
		{"首尾空白", "  " + base + "/api/v1/case-mindmap/" + encodedKey + "\n", want},
	}
	for _, tc := range cases {
		if got := caseImportQcInfraCasesURL(base, tc.ref); got != tc.want {
			t.Errorf("%s: caseImportQcInfraCasesURL(%q) = %q, want %q", tc.name, tc.ref, got, tc.want)
		}
	}
}

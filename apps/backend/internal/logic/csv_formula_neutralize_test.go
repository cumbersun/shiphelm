package logic

import (
	"bytes"
	"strings"
	"testing"
)

func TestNeutralizeCSVFormulaInjectionEscapesAllTriggers(t *testing.T) {
	// 渗透报告里用的是 =1+1；另外三个是同族的等价触发字符。
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"equals", "=1+1\n", "'=1+1\n"},
		{"plus", "+cmd|'/c calc'!A0\n", "'+cmd|'/c calc'!A0\n"},
		{"minus", "-2+3\n", "'-2+3\n"},
		{"at", "@SUM(1+1)\n", "'@SUM(1+1)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := neutralizeCSVFormulaInjection([]byte(tc.in))
			if !changed {
				t.Fatalf("changed = false, want true for %q", tc.in)
			}
			// csv.Writer 会按需要给含特殊字符的字段补引号，所以比"首字符已中和"而不是逐字节相等。
			if !strings.HasPrefix(strings.TrimPrefix(string(got), `"`), "'") {
				t.Fatalf("got = %q, want a leading single quote", got)
			}
		})
	}
}

func TestNeutralizeCSVFormulaInjectionEscapesEveryCell(t *testing.T) {
	// 危险字符不只出现在第一列/第一行。
	in := "name,formula\nok,=1+1\n-bad,safe\n"
	got, changed := neutralizeCSVFormulaInjection([]byte(in))
	if !changed {
		t.Fatal("changed = false, want true")
	}
	text := string(got)
	if !strings.Contains(text, "'=1+1") {
		t.Fatalf("got = %q, want second-column formula neutralized", text)
	}
	if !strings.Contains(text, "'-bad") {
		t.Fatalf("got = %q, want first-column formula neutralized", text)
	}
	if !strings.Contains(text, "name,formula") {
		t.Fatalf("got = %q, want header preserved", text)
	}
}

func TestNeutralizeCSVFormulaInjectionLeavesCleanFileByteIdentical(t *testing.T) {
	// AC-3.3：没有危险字符的正常 CSV 必须逐字节不变——中和不能顺手规范化别人的文件。
	in := []byte("name,amount\r\n\"Zhang, San\",100\r\nLi Si,200\r\n")
	got, changed := neutralizeCSVFormulaInjection(in)
	if changed {
		t.Fatal("changed = true, want false for a clean file")
	}
	if !bytes.Equal(got, in) {
		t.Fatalf("got = %q, want byte-identical %q", got, in)
	}
}

func TestNeutralizeCSVFormulaInjectionPreservesBOM(t *testing.T) {
	// 带 BOM 的 CSV 在 Windows 上很常见，剥掉会让中文变乱码。
	in := append(append([]byte{}, utf8BOM...), []byte("=1+1\n")...)
	got, changed := neutralizeCSVFormulaInjection(in)
	if !changed {
		t.Fatal("changed = false, want true")
	}
	if !bytes.HasPrefix(got, utf8BOM) {
		t.Fatalf("got = %q, want BOM preserved", got)
	}
}

func TestNeutralizeCSVFormulaInjectionIsNoopOnUnparsableInput(t *testing.T) {
	// 中和是加固不是校验：解析不了就原样放行，不能把用户的上传拒掉。
	in := []byte{0x00, 0x01, 0x02}
	got, changed := neutralizeCSVFormulaInjection(in)
	if changed {
		t.Fatal("changed = true, want false")
	}
	if !bytes.Equal(got, in) {
		t.Fatalf("got = %q, want untouched", got)
	}
}

func TestNeutralizeCSVFormulaInjectionHandlesEmptyBody(t *testing.T) {
	got, changed := neutralizeCSVFormulaInjection(nil)
	if changed || got != nil {
		t.Fatalf("got = %q changed = %v, want nil/false", got, changed)
	}
}

func TestNeedsCSVFormulaEscapeOnlyLooksAtFirstChar(t *testing.T) {
	// 中间出现 = 或 + 不构成公式，不该误伤（例如 a=b、1+1 作为纯文本内容）。
	if needsCSVFormulaEscape("a=b") {
		t.Fatal("a=b should not be escaped")
	}
	if needsCSVFormulaEscape("") {
		t.Fatal("empty field should not be escaped")
	}
	for _, trigger := range []string{"=x", "+x", "-x", "@x", "\tx", "\rx"} {
		if !needsCSVFormulaEscape(trigger) {
			t.Fatalf("%q should be escaped", trigger)
		}
	}
}

func TestIsCSVMaterialContentTypeOnlyMatchesCSV(t *testing.T) {
	for _, ok := range []string{"text/csv", "TEXT/CSV", "text/csv; charset=utf-8"} {
		if !isCSVMaterialContentType(ok) {
			t.Fatalf("%q should be treated as CSV", ok)
		}
	}
	// .txt/.md 走下载响应头防护，不在这里改内容。
	for _, no := range []string{"text/plain", "text/markdown", "image/png", ""} {
		if isCSVMaterialContentType(no) {
			t.Fatalf("%q should not be treated as CSV", no)
		}
	}
}

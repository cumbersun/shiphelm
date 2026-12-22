package logic

import (
	"bytes"
	"encoding/csv"
	"strings"
)

// CSV 公式注入中和（REQ-5209 / 2026-09 安全扫描，低危）。
//
// 背景：/api/projects/materials 允许上传 CSV 并原样生成可下载 URL。攻击者把
// `=1+1`（或 `+cmd`、`-2+3`、`@SUM(...)`、DDE 那一族）写进单元格，评审同事下载后用
// Excel/Numbers/WPS 打开，表格工具会把它当公式求值——轻则显示错误数据，重则触发
// 外部数据请求。这类内容在"文件本身"层面完全合法，所以挡不住上传，只能中和内容或
// 阻止表格工具直接打开。
//
// 为什么只中和、不拒绝：物料是评审材料，拒绝上传会误伤正常表格（公式本来就合法）。
// 为什么只做 requirement-attachment 这一类：它是"会被别人当评审材料打开"的那类，
// 风险面明确；其余类别（富文本内嵌、导出包等）改内容的代价大于收益，不动。
//
// 中和方式沿用 OWASP 的建议：给以危险字符开头的单元格加一个前导单引号，表格工具
// 会把整格当文本。代价是下载回来的文件与上传时不再逐字节相同，因此上传响应里要
// 明确告知已中和（调用方负责），不能悄悄改用户的数据。

// csvFormulaTriggers 是表格工具会当成公式起始的字符。
// Tab / CR 也在内：它们能让危险字符躲过"首字符是 = 吗"这种朴素检查。
const csvFormulaTriggers = "=+-@\t\r"

// utf8BOM 需要原样保留——很多 Windows 上的 CSV 靠它识别编码，剥掉会让中文变乱码。
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// neutralizeCSVFormulaInjection 给每个以公式触发字符开头的单元格加前导单引号。
//
// 返回 (处理后的内容, 是否发生了改动)。解析失败时原样返回并报 false——
// 中和是加固，不是校验；不能因为一个我们解析不了的 CSV 就拒掉用户的上传。
func neutralizeCSVFormulaInjection(body []byte) ([]byte, bool) {
	if len(body) == 0 {
		return body, false
	}
	hadBOM := bytes.HasPrefix(body, utf8BOM)
	payload := body
	if hadBOM {
		payload = body[len(utf8BOM):]
	}

	reader := csv.NewReader(bytes.NewReader(payload))
	// 每行列数不固定是常态（尾行、注释行），不能让它当错误。
	reader.FieldsPerRecord = -1
	// 现实里的 CSV 经常有不规范引号；宁可宽松解析，也不要因为解析失败就放弃中和。
	reader.LazyQuotes = true

	records, err := reader.ReadAll()
	if err != nil || len(records) == 0 {
		return body, false
	}

	changed := false
	for _, record := range records {
		for i, field := range record {
			if needsCSVFormulaEscape(field) {
				record[i] = "'" + field
				changed = true
			}
		}
	}
	if !changed {
		return body, false
	}

	var out bytes.Buffer
	if hadBOM {
		out.Write(utf8BOM)
	}
	writer := csv.NewWriter(&out)
	if err := writer.WriteAll(records); err != nil {
		return body, false
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return body, false
	}
	return out.Bytes(), true
}

// needsCSVFormulaEscape 判断单元格是否会被表格工具当成公式。
// 只看首字符：中间出现 = 或 + 不构成公式。
func needsCSVFormulaEscape(field string) bool {
	if field == "" {
		return false
	}
	return strings.ContainsRune(csvFormulaTriggers, rune(field[0]))
}

// isCSVMaterialContentType 只认 CSV。
// .txt/.md 同样能被表格工具导入，但它们不是表格格式，逐单元格改写会破坏正文；
// 那两类靠下载响应头（attachment + nosniff）防护，不在这里动内容。
func isCSVMaterialContentType(contentType string) bool {
	return strings.EqualFold(strings.TrimSpace(strings.Split(contentType, ";")[0]), "text/csv")
}

// requirementAttachmentMaterialCategory 与前端 attachmentApi.ts 的
// REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY 一一对应。前端改了这个值必须同步改这里，
// 否则中和会静默失效——上传照常成功、响应照常 200，只是不再中和，没有任何报错。
const requirementAttachmentMaterialCategory = "requirement-attachment"

func isRequirementAttachmentMaterialCategory(category string) bool {
	return strings.EqualFold(strings.TrimSpace(category), requirementAttachmentMaterialCategory)
}

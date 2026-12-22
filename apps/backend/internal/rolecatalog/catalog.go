// Package rolecatalog defines the canonical role catalog used by the resource pool.
package rolecatalog

import "strings"

type Definition struct {
	Key         string
	Description string
}

var definitions = []Definition{
	{Key: "PMO", Description: "项目统筹 / PMO"},
	{Key: "PD", Description: "产品"},
	{Key: "FE", Description: "前端"},
	{Key: "BE", Description: "后端"},
	{Key: "WBE", Description: "Web 后端"},
	{Key: "ENGINE", Description: "引擎"},
	{Key: "QC", Description: "测试 / 质量"},
	{Key: "APPQC", Description: "客户端测试 / 质量"},
	{Key: "Design", Description: "设计"},
	{Key: "OPS", Description: "运维"},
	{Key: "INFRA", Description: "基础设施"},
	{Key: "HR", Description: "人力"},
	{Key: "TS", Description: "技术支持"},
	{Key: "BI", Description: "商业智能 / 数据报表"},
	{Key: "SEO", Description: "搜索优化"},
	{Key: "APP", Description: "客户端应用"},
	{Key: "GA", Description: "GA"},
	{Key: "SEC", Description: "SEC"},
	{Key: "DATA", Description: "数据"},
	{Key: "OTHER", Description: "其他"},
}

var canonicalKeys = map[string]string{
	"PMO": "PMO", "PM": "PMO",
	"PD": "PD", "PDO": "PD",
	"FE": "FE",
	"BE": "BE", "API": "BE", "TP": "BE",
	"WBE":     "WBE",
	"ANDROID": "APP",
	"FLUTTER": "APP",
	"IOS":     "APP",
	"ENGINE":  "ENGINE",
	"ARCH":    "BE",
	"RD":      "BE", "DEV": "BE",
	"QC": "QC", "QCO": "QC",
	"APPQC":  "APPQC",
	"DESIGN": "Design", "UXO": "Design", "VISUAL": "Design", "UI": "Design", "CD": "Design",
	"OPS":   "OPS",
	"INFRA": "INFRA",
	"HR":    "HR", "HRBP": "HR",
	"TS":      "TS",
	"BI":      "BI",
	"DBA":     "DATA",
	"SEO":     "SEO",
	"ASO":     "SEO",
	"CONTENT": "SEO",
	"APP":     "APP",
	"ADMIN":   "WBE",
	"GA":      "GA",
	"SEC":     "SEC",
	"DATA":    "DATA",
	"OTHER":   "OTHER", "TO": "OTHER", "TST": "OTHER", "OWNER": "OTHER", "ONCALL": "OTHER", "WATCHER": "OTHER",
}

func Definitions() []Definition {
	return append([]Definition(nil), definitions...)
}

func Keys() []string {
	keys := make([]string, len(definitions))
	for i, definition := range definitions {
		keys[i] = definition.Key
	}
	return keys
}

// CanonicalKey resolves a canonical key or a PRD legacy alias. Unknown values
// return false so callers can distinguish malformed input from a role to map.
func CanonicalKey(value string) (string, bool) {
	key, ok := canonicalKeys[strings.ToUpper(strings.TrimSpace(value))]
	return key, ok
}

// SameRole compares stored role codes, including legacy aliases.
func SameRole(left, right string) bool {
	a, ok := CanonicalKey(left)
	b, valid := CanonicalKey(right)
	return (ok && valid && a == b) || strings.EqualFold(left, right)
}

// CanonicalizeCandidates keeps recognized role tokens in source order. Unknown
// segments in composite Lark names are ignored; if no role token is recognized,
// the PRD fallback role OTHER is returned.
func CanonicalizeCandidates(candidates []string) []string {
	seen := make(map[string]struct{}, len(candidates))
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		key, ok := CanonicalKey(candidate)
		if !ok {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, key)
	}
	if len(result) == 0 && len(candidates) > 0 {
		return []string{"OTHER"}
	}
	return result
}

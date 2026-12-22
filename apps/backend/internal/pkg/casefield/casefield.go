// Package casefield 实现自定义字段校验 Validate(defs, content, base)（技术方案 §5.4/§7）。
// 提交、导入、提案接受、合并输出四条路径共用：
//   - lifecycle=DRAFT 只校验类型、放宽必填（§5.1）；
//   - 停用键：值相对 base 未变 → 放行（旧值原样保留），变化或新写入 → 拒绝（#85）；
//   - 枚举类违规携带 ValidValues，供 Agent 自修复重试（§19-13）；
//   - 字典外的键原样放行（历史属性保留原键，统一分析 §3.4）。
package casefield

import "time"

// Type 字段类型。
type Type string

const (
	TypeText   Type = "text"
	TypeSelect Type = "select"
	TypeMulti  Type = "multi"
	TypeDate   Type = "date"
)

// Lifecycle 校验口径（与 cases.lifecycle 对应；DEPRECATED 不可提交由上层拦截）。
const (
	LifecycleDraft  = "DRAFT"
	LifecycleActive = "ACTIVE"
)

// Def 业务线级字段定义（来源 case_field_defs）。
type Def struct {
	Key      string
	Type     Type
	Required bool
	Options  []string // select/multi 的合法值
	Disabled bool     // 停用：不删历史值
}

// 违规码（§18 CASE_FIELD_VALIDATION 的明细码）。
const (
	CodeRequired      = "REQUIRED"
	CodeInvalidOption = "INVALID_OPTION"
	CodeInvalidDate   = "INVALID_DATE"
	CodeDisabledField = "DISABLED_FIELD"
)

// Violation 一条校验违规；ValidValues 为枚举类错误的合法值清单。
type Violation struct {
	Key         string   `json:"key"`
	Code        string   `json:"code"`
	Message     string   `json:"message"`
	ValidValues []string `json:"valid_values,omitempty"`
}

// Validate 校验 content；base 为该用例提交前的字段值（新建传 nil）。
// 返回空切片即通过。
func Validate(defs []Def, content, base map[string]string, lifecycle string) []Violation {
	var out []Violation
	for _, d := range defs {
		val, written := content[d.Key]
		prev := ""
		if base != nil {
			prev = base[d.Key]
		}

		if d.Disabled {
			if written && val != prev {
				out = append(out, Violation{Key: d.Key, Code: CodeDisabledField,
					Message: "字段已停用：旧值可原样保留，不可修改或新写入"})
			}
			continue
		}

		if val == "" {
			if d.Required && lifecycle != LifecycleDraft {
				out = append(out, Violation{Key: d.Key, Code: CodeRequired, Message: "必填字段缺失"})
			}
			continue
		}

		switch d.Type {
		case TypeSelect:
			if !contains(d.Options, val) {
				out = append(out, Violation{Key: d.Key, Code: CodeInvalidOption,
					Message: "取值不在字典枚举内", ValidValues: d.Options})
			}
		case TypeMulti:
			// 多选值以 \x1f 连接（与 casehash 归一口径一致），逐项校验。
			for _, v := range splitMulti(val) {
				if !contains(d.Options, v) {
					out = append(out, Violation{Key: d.Key, Code: CodeInvalidOption,
						Message: "多选取值不在字典枚举内", ValidValues: d.Options})
					break
				}
			}
		case TypeDate:
			if _, err := time.Parse("2006-01-02", val); err != nil {
				out = append(out, Violation{Key: d.Key, Code: CodeInvalidDate,
					Message: "日期格式须为 YYYY-MM-DD"})
			}
		}
	}
	return out
}

func contains(opts []string, v string) bool {
	for _, o := range opts {
		if o == v {
			return true
		}
	}
	return false
}

func splitMulti(v string) []string {
	var out []string
	cur := ""
	for _, r := range v {
		if r == '\x1f' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	out = append(out, cur)
	return out
}

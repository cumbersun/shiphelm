// Package casehash 实现用例内容哈希 CaseContentHashV1（技术方案 §5.4）。
// 「内容是否变更」的唯一口径：失效复核与通过展示共用。
// 覆盖字段：标题、前置条件、steps（按文档顺序，不含 sid）、测试对象、测试类型、custom_fields。
// 规范化：custom_fields 只保留显式写入的非空键（缺键、null、空串等价）；
// 序列化为规范 JSON（固定键序、数组保序、无空白、UTF-8）后 SHA-256。
// 任何覆盖清单 / 归一 / 序列化规则的修订都必须发布新的 Version 并走离线重算迁移。
package casehash

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Version 当前哈希口径版本（CaseContentHashV1）。
const Version = 1

// Step 一条步骤与其对应预期（sid 不参与哈希，故不在此结构中）。
type Step struct {
	Step     string
	Expected string
}

// Content 参与哈希的用例内容（等级、标签、分组、lifecycle 属负责人确认桶，不在此结构中）。
type Content struct {
	Title        string
	Precondition string
	Steps        []Step
	TestObject   string
	TestType     string
	CustomFields map[string]any
}

type canonicalStep struct {
	Step     string `json:"step"`
	Expected string `json:"expected"`
}

type canonicalContent struct {
	Title        string            `json:"title"`
	Precondition string            `json:"precondition"`
	Steps        []canonicalStep   `json:"steps"`
	TestObject   string            `json:"test_object"`
	TestType     string            `json:"test_type"`
	CustomFields map[string]string `json:"custom_fields"`
}

// Canonical 返回内容的规范 JSON 字节串（哈希输入；也用于调试与迁移对拍）。
func Canonical(c Content) []byte {
	cc := canonicalContent{
		Title:        c.Title,
		Precondition: c.Precondition,
		Steps:        make([]canonicalStep, 0, len(c.Steps)),
		TestObject:   c.TestObject,
		TestType:     c.TestType,
		CustomFields: normalizeCustomFields(c.CustomFields),
	}
	for _, s := range c.Steps {
		cc.Steps = append(cc.Steps, canonicalStep{Step: s.Step, Expected: s.Expected})
	}
	// encoding/json：struct 字段按声明序、map 键按字典序，天然满足固定键序；
	// 默认无多余空白，HTML 转义不影响确定性。
	b, err := json.Marshal(cc)
	if err != nil {
		// Content 内只有字符串与可字符串化值，Marshal 不应失败；失败属编程错误。
		panic(fmt.Sprintf("casehash: marshal canonical content: %v", err))
	}
	return b
}

// HashV1 计算 CaseContentHashV1（sha256 hex，64 字符）。
func HashV1(c Content) string {
	sum := sha256.Sum256(Canonical(c))
	return hex.EncodeToString(sum[:])
}

// normalizeCustomFields 只保留显式写入的非空键；值统一为确定性字符串表示。
// 多选值（[]string / []any）排序后以 \x1f（unit separator）连接——该分隔符不会出现在业务文本中，
// 且 map 值整体经 JSON 字符串转义，无碰撞歧义。
func normalizeCustomFields(in map[string]any) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		s, ok := stringifyFieldValue(v)
		if !ok || s == "" {
			continue
		}
		out[k] = s
	}
	return out
}

func stringifyFieldValue(v any) (string, bool) {
	switch t := v.(type) {
	case nil:
		return "", false
	case string:
		return t, true
	case []string:
		vals := append([]string(nil), t...)
		sort.Strings(vals)
		return strings.Join(vals, "\x1f"), len(vals) > 0
	case []any:
		vals := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := stringifyFieldValue(e); ok && s != "" {
				vals = append(vals, s)
			}
		}
		sort.Strings(vals)
		return strings.Join(vals, "\x1f"), len(vals) > 0
	case fmt.Stringer:
		return t.String(), true
	case float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, bool:
		return fmt.Sprintf("%v", t), true
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
}

package caseimport

import "fmt"

// Parse 按指定方言将输入解析为统一中间表示；解析器为纯函数，不做任何 IO。
func Parse(kind Kind, input []byte) (*Set, error) {
	switch kind {
	case KindCaseDesign:
		return parseCaseDesign(input)
	case KindAacw:
		return parseAacw(input)
	case KindSevenLevel:
		return parseSevenLevel(input)
	case KindMultica:
		return parseMultica(input)
	case KindAtk:
		return parseAtk(input)
	case KindMeegleTree:
		return parseMeegleTree(input)
	case KindQcInfra:
		return parseQcInfra(input)
	case KindPlain:
		return parsePlain(input), nil
	default:
		return nil, fmt.Errorf("不支持的用例来源类型: %s", kind)
	}
}

package operator

// TemporalOperators exposes the shared calendar filter menu with stable wire keys.
func TemporalOperators() []OperatorMeta {
	result := []OperatorMeta{OpEqualsMeta, OpNotEqualsMeta, OpGtMeta, OpGteMeta, OpLtMeta, OpLteMeta, OpIsEmptyMeta, OpIsNotEmptyMeta, OpBetweenMeta}
	labels := map[OperatorType]string{OpGt: "大于", OpGte: "大于等于", OpLt: "小于", OpLte: "小于等于", OpBetween: "在区间"}
	for i := range result {
		if label, ok := labels[result[i].Operator]; ok {
			result[i].DisplayName = label
		}
	}
	return result
}

package review

import "github.com/zeromicro/go-zero/core/logx"

// IsNoticeRequirementType 按中文枚举值判断是否属于通知分类。
func IsNoticeRequirementType(value string) bool {
	return contains(NoticeRequirementTypes, value)
}

// LarkNoticeRequirementType 需求类型属于通知分类时打一行日志。
func LarkNoticeRequirementType(value *string) {
	if value == nil || !IsNoticeRequirementType(*value) {
		return
	}
	logx.Infof("[requirement-type] matched notice category value=%s", *value)
}

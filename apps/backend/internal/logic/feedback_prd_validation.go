package logic

import "gateai_aicp/apps/backend/internal/types"

var feedbackIssueTypeChoices = []string{"功能缺失问题", "交互优化问题", "文案优化问题", "开发配置问题", "运维配置问题", "运营配置问题", "代码类问题", "代码类问题-未通知测试", "网络/卡顿问题", "风控/合规问题", "性能问题", "兼容性问题", "脚本类问题"}

func feedbackChoice(value *string, choices []string) bool {
	if value == nil {
		return false
	}
	for _, choice := range choices {
		if *value == choice {
			return true
		}
	}
	return false
}

func validateFeedbackConfirmation(kind, action string, value *types.FeedbackIssueConfirmation) error {
	if value == nil || value.Completed == nil {
		return feedbackFieldError("confirmation.completed", "请选择确认结果是否完成")
	}
	if (kind == "issue" || action == "return_processing") && (value.Comment == nil || !feedbackDescriptionPresent(*value.Comment)) {
		return feedbackFieldError("confirmation.comment", "请填写 TS 反馈")
	}
	return nil
}

func validateFeedbackReview(value any, required bool) error {
	type dimension struct {
		key                 string
		result, description *string
	}
	dimensions := []dimension{}
	switch v := value.(type) {
	case *types.FeedbackSuggestionReview:
		dimensions = []dimension{{"timeliness", v.Timeliness, v.TimelinessDescription}, {"accuracy", v.Accuracy, v.AccuracyDescription}, {"resolutionRate", v.ResolutionRate, v.ResolutionRateDescription}}
	case *types.FeedbackIssueReview:
		for _, field := range []struct {
			key   string
			value *types.FeedbackQualityDimension
		}{{"timeliness", v.Timeliness}, {"analysis", v.Analysis}, {"accuracy", v.Accuracy}, {"reasonableness", v.Reasonableness}} {
			d := dimension{key: field.key}
			if field.value != nil {
				d.result = field.value.Result
				d.description = field.value.ProblemDescription
			}
			dimensions = append(dimensions, d)
		}
		if (required || v.ProductSuggestion != nil) && (v.ProductSuggestion == nil || (*v.ProductSuggestion != "有" && *v.ProductSuggestion != "无" && *v.ProductSuggestion != "补充完善")) {
			return feedbackFieldError("review.productSuggestion", "请选择产品建议")
		}
	default:
		return nil
	}
	for _, d := range dimensions {
		path := "review." + d.key
		descPath := path + "Description"
		if _, ok := value.(*types.FeedbackIssueReview); ok {
			path += ".result"
			descPath = "review." + d.key + ".problemDescription"
		}
		if d.result == nil || *d.result == "" {
			if required {
				return feedbackFieldError(path, "请选择审核结果")
			}
			continue
		}
		if !feedbackReviewChoice(d.result) && !(d.key == "accuracy" && *d.result == "修正回复") {
			return feedbackFieldError(path, "请选择有效的审核结果")
		}
		if required && *d.result != "检查通过" && (d.description == nil || !feedbackDescriptionPresent(*d.description)) {
			return feedbackFieldError(descPath, "请填写问题描述")
		}
	}
	return nil
}

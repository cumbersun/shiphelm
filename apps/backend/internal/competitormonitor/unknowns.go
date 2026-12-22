package competitormonitor

import (
	"net/url"
	"regexp"
	"strings"
)

var internalUnknownCode = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)+$`)

// unknownText changes only card presentation, never the immutable report snapshot.
// Free-text uncertainties remain intact; known machine codes get readable labels.
func unknownText(r Report, values []string) string {
	labels := map[string]string{
		"official_production_signer_trust":                 "官方生产签名的可信性尚未验证",
		"compatible_trusted_baseline":                      "对比基线是否可信、兼容尚待确认",
		"runtime_flow":                                     "实际操作流程尚未验证",
		"activation_and_rollout":                           "功能是否启用及灰度范围尚未确认",
		"region_scope":                                     "适用地区尚未确认",
		"backend_enforcement":                              "后端规则是否实际生效尚未验证",
		"controlled_function_point_unmapped":               "功能点尚未完成归类",
		"independent_entry_or_control_anchor_not_verified": "是否存在独立功能入口或控制项尚未验证",
		"current_report_not_uploaded":                      "报告上传状态尚未确认",
	}
	reportURL, err := url.Parse(r.ReportURL)
	hasReport := err == nil && reportURL.Scheme == "https" && reportURL.Host != "" && reportURL.User == nil
	lines := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		text := strings.TrimSpace(value)
		if text == "" {
			continue
		}
		if text == "current_report_not_uploaded" && hasReport {
			continue
		}
		if label, ok := labels[text]; ok {
			text = label
		} else if internalUnknownCode.MatchString(text) {
			text = "其他验证项尚待确认，详见原始记录"
		}
		if !seen[text] {
			seen[text] = true
			lines = append(lines, "- "+text)
		}
	}
	if len(lines) == 0 {
		return "未提供待确认项"
	}
	return strings.Join(lines, "\n")
}

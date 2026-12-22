package provider

import "regexp"

// Classify explicit provider diagnostics; HTTP 429 alone does not prove quota exhaustion.
func providerFailureCategory(message string) string {
	for _, rule := range []struct{ code, pattern string }{
		{"provider_insufficient_balance", "(?i)insufficient[_ ](?:balance|credits|funds)|credit balance.{0,30}(?:low|exhausted|insufficient)|余额不足"},
		{"provider_quota_exhausted", "(?i)insufficient_quota|quota[_ ](?:exceeded|exhausted)|(?:usage|spending|monthly|weekly|daily) limit|hit your.{0,20}limit|额度.{0,10}(?:耗尽|用完|不足)"},
		{"provider_model_unavailable", "(?i)model_not_found|unsupported_model|invalid_model|(?:model|模型).{0,100}(?:not found|does not exist|not available|unavailable|not supported|no access|do not have access|不可用|不存在|无权)"},
		{"provider_rate_limited", "(?i)rate[_ -]?limit|too many requests|限流|请求过于频繁|\\b429\\b"},
	} {
		if regexp.MustCompile(rule.pattern).MatchString(message) {
			return rule.code
		}
	}
	return ""
}

package larkopenapi

import (
	"errors"
	"strings"
	"unicode"
)

// chatAPIError 保留内部结构化权限判定；Error 文本不输出上游正文或人员名单。
type chatAPIError struct {
	Code              int    `json:"code"`
	Msg               string `json:"msg"`
	statusCode        int
	retryAfterSeconds int
	text              string
}

func (e *chatAPIError) Error() string { return e.text }

// isUnnamedMemberPermissionError 只识别加成员接口明确的无名单权限错误。
func isUnnamedMemberPermissionError(err error) bool {
	var apiErr *chatAPIError
	return errors.As(err, &apiErr) && apiErr.Code == 232024 &&
		strings.HasPrefix(apiErr.Msg, "Users do not have the visibility of the app") &&
		!strings.Contains(apiErr.Msg, "bot is invisible to user ids:")
}

const (
	invisibleUserIDsMarker  = "bot is invisible to user ids:"
	invalidUserIDsMarker    = "invalid user ids:"
	unavailableBotIDsMarker = "unavailable ids:"
)

// ExcludeInvisibleUsers 仅剔除飞书明确指出且属于本次请求的不可见用户。
// 其他无效标识、缺少名单或未知错误均不猜测，交由调用方正常报错。
func ExcludeInvisibleUsers(err error, ids []string) (kept, excluded []string) {
	return excludeListedIDs(err, ids, invisibleUserIDsMarker)
}

// ExcludeCreateChatUsers 建群时被飞书点名拒绝的成员：不可见，或已失效（如离职账号）。
func ExcludeCreateChatUsers(err error, ids []string) (kept, excluded []string) {
	return excludeListedIDs(err, ids, invisibleUserIDsMarker, invalidUserIDsMarker)
}

// ExcludeCreateChatBots 建群时被飞书判为不可用的机器人（如 AppID 不属于当前租户）。
func ExcludeCreateChatBots(err error, botIDs []string) (kept, excluded []string) {
	return excludeListedIDs(err, botIDs, unavailableBotIDsMarker)
}

// excludeListedIDs 从飞书错误里按标记取出名单，只剔除属于本次请求的 ID。
func excludeListedIDs(err error, ids []string, markers ...string) (kept, excluded []string) {
	var apiErr *chatAPIError
	if !errors.As(err, &apiErr) || (apiErr.Code != 232043 && apiErr.Code != 232024) {
		return ids, nil
	}
	listed := make([]string, 0)
	for _, marker := range markers {
		listed = append(listed, listedIDs(apiErr.Msg, marker)...)
	}
	if len(listed) == 0 {
		return ids, nil
	}
	bad := make(map[string]bool)
	for _, id := range listed {
		// 优先使用精确 ID；飞书返回大小写不同的 ID 时，只接受唯一对应。
		matched := ""
		ambiguous := false
		for _, candidate := range ids {
			if candidate == id {
				matched = candidate
				ambiguous = false
				break
			}
			if strings.EqualFold(candidate, id) {
				if matched != "" && matched != candidate {
					ambiguous = true
				}
				matched = candidate
			}
		}
		if matched != "" && !ambiguous {
			bad[matched] = true
		}
	}
	seen := make(map[string]bool)
	for _, id := range ids {
		if bad[id] {
			if !seen[id] {
				excluded = append(excluded, id)
				seen[id] = true
			}
		} else {
			kept = append(kept, id)
		}
	}
	return kept, excluded
}

// listedIDs 解析 marker 后紧跟的 [a, b] 名单；格式不符时返回空，不猜测。
func listedIDs(msg, marker string) []string {
	_, rest, ok := strings.Cut(msg, marker)
	if !ok {
		return nil
	}
	rest = strings.TrimSpace(rest)
	if !strings.HasPrefix(rest, "[") {
		return nil
	}
	list, _, ok := strings.Cut(rest[1:], "]")
	if !ok {
		return nil
	}
	out := make([]string, 0)
	for _, id := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if id = strings.Trim(id, `"'`); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// AddChatMembersResult 区分需要继续重试的无效账号与本轮明确跳过的权限受限账号。
type AddChatMembersResult struct {
	RejectedIDs []string
	ExcludedIDs []string
}

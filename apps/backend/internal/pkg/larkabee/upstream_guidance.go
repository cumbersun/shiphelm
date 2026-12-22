package larkabee

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// upstreamGuidance 是 ISH 随错误码一起给出的中文说明和下一步动作（reason / action）。
// 说明会直接展示给群成员，所以只收短的、以中文为主、不含链接和控制字符的文本，其余当没有。
type upstreamGuidance struct {
	Reason string
	Action string
}

const (
	maxGuidanceRunes    = 120
	upstreamActionReset = "new_thread"
)

func checkedGuidance(reason, action string) upstreamGuidance {
	reason = strings.TrimSpace(reason)
	if !limenErrorActions[action] {
		action = ""
	}
	if reason == "" || !utf8.ValidString(reason) || utf8.RuneCountInString(reason) > maxGuidanceRunes || strings.Contains(reason, "://") {
		return upstreamGuidance{Action: action}
	}
	han := false
	for _, r := range reason {
		if unicode.IsControl(r) || r == '<' || r == '>' {
			return upstreamGuidance{Action: action}
		}
		han = han || unicode.Is(unicode.Han, r)
	}
	if !han {
		reason = ""
	}
	return upstreamGuidance{Reason: reason, Action: action}
}

var limenErrorActions = map[string]bool{"wait": true, "new_thread": true, "reupload": true, "shorten": true, "resend": true, "none": true}

// errTurnRejected 标记「这一轮的第一次请求就被拒绝」。后续催办被拒不算：前一次可能已经执行。
var errTurnRejected = errors.New("Abee turn was rejected before it started")

// rejectedBeforeRun 判断这次请求是不是被 ISH 用 4xx 明确拒绝：远端一定没有起 run。
func rejectedBeforeRun(err error) (*LimenHTTPError, bool) {
	var httpErr *LimenHTTPError
	if errors.As(err, &httpErr) && httpErr.Status >= 400 && httpErr.Status < 500 {
		return httpErr, true
	}
	return nil, false
}

// failureReply 把 ISH 给的原因说给用户听；没有原因时返回空串，由调用方用通用文案。
func failureReply(err error) string {
	if httpErr, ok := rejectedBeforeRun(err); ok && errors.Is(err, errTurnRejected) && httpErr.Guidance.Reason != "" {
		return "这条消息没有开始处理：" + httpErr.Guidance.Reason
	}
	var upstream *abeeStreamUpstreamError
	if errors.As(err, &upstream) && upstream.guidance.Reason != "" {
		return "Abee 这次没有处理完：" + upstream.guidance.Reason + "涉及创建或修改时，请先核对执行结果，勿直接重复提交。"
	}
	return ""
}

package webhook

import (
	"encoding/json"
	"fmt"
	"strings"
)

// BodyVerdict 是对「对方回了 2xx，但它到底收没收下」的判断。
//
// 这个类型存在的理由，是我们原来把 `HTTP 2xx` 直接等同于「已送达」——
// 而 Lark 群机器人**失败也回 200**，错误藏在响应体的 code 里。
// 实测：21 条被记成「已送达」的投递，一条都没进群。
//
// 后果不是文案难看，是**整套治理被架空**：自动暂停永不触发、重试永不发生、
// 投递记录永远绿色。一个永远收不到消息的订阅，在系统里显示"健康"。
// 这是最坏的一类故障——故障本身不可见。
type BodyVerdict struct {
	// Accepted 对方是否收下了。判不出来时为 true（见 Confirmed）。
	Accepted bool
	// Confirmed 我们**有没有能力**确认这件事。
	// false 表示"只知道对方应答了 2xx，不知道它收没收下"——
	// 页面必须如实这么说，不许写成「已送达」。
	Confirmed bool
	// Retryable 这次不成功是不是暂时的。配置类错误重试只会把失败计数刷满。
	Retryable bool
	// Reason 没收下时给人看的原因。
	Reason string
}

// JudgeBody 在对方回了 2xx 之后，按这条订阅的输出格式判断它到底收没收下。
//
// 只有我们**替用户做了格式变换**的 preset 才有判据——因为那时候我们知道对方是谁、
// 它的成功长什么样。原始 JSON（custom）是发给用户自己的服务的，
// 它的响应体语义只有它自己知道，我们不去猜：对标 GitLab，2xx 即视为成功，
// 但页面上如实说「对方已应答」，并把响应体原文摆出来让人自己判断。
func JudgeBody(preset string, body []byte) BodyVerdict {
	if strings.TrimSpace(preset) != PresetLarkBot {
		return BodyVerdict{Accepted: true, Confirmed: false}
	}
	return judgeLarkBody(body)
}

// larkRetryableCodes 只有"等一下再试可能就好了"的才算可重试。
// 11232 是频率限制；其余 19xxx/9499 都是令牌、参数、权限这类配置问题，
// 重试一百次也还是同一个结果，只会把连续失败计数刷满、把订阅自动停掉。
var larkRetryableCodes = map[int]bool{11232: true}

// larkCodeHints 把 Lark 的错误码翻成"下一步该去做什么"。
// 认不出的码不编，只透出 Lark 自己的 msg。
var larkCodeHints = map[int]string{
	19001: "机器人地址无效：机器人可能已被移除或地址有误，请在群设置中重新获取",
	19002: "报文格式错误（平台内部问题，请联系我们）",
	19021: "签名校验未通过：该机器人已启用签名校验，平台当前不支持，请在群设置中关闭",
	19022: "机器人已启用 IP 白名单，平台出口 IP 不在名单内",
	19024: "机器人已设置关键词，消息内容未包含该关键词",
	11232: "发送过于频繁已被限流，平台将稍后自动重试",
	9499:  "Lark 判定该请求不合法",
}

func judgeLarkBody(body []byte) BodyVerdict {
	var parsed struct {
		Code       *int   `json:"code"`
		Msg        string `json:"msg"`
		StatusCode *int   `json:"StatusCode"`
		StatusMsg  string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		// 判不出来就不判。用户可能把"Lark 格式"配给了一个并非 Lark 的地址，
		// 也可能 Lark 改了协议。宁可放过，也不能凭猜把别人的订阅停掉——
		// 生产上出过"拦了不该拦的人"的 P0，权限与门禁一律从宽。
		return BodyVerdict{Accepted: true, Confirmed: false}
	}
	code, msg := parsed.Code, parsed.Msg
	if code == nil {
		code, msg = parsed.StatusCode, parsed.StatusMsg
	}
	if code == nil {
		return BodyVerdict{Accepted: true, Confirmed: false}
	}
	if *code == 0 {
		return BodyVerdict{Accepted: true, Confirmed: true}
	}

	reason := fmt.Sprintf("Lark 没收下（code %d）", *code)
	if hint, ok := larkCodeHints[*code]; ok {
		reason += "：" + hint
	}
	if msg = strings.TrimSpace(msg); msg != "" {
		reason += "（Lark 原话：" + msg + "）"
	}
	return BodyVerdict{
		Accepted:  false,
		Confirmed: true,
		Retryable: larkRetryableCodes[*code],
		Reason:    reason,
	}
}

// HasBodyVerdict 这个输出格式有没有"对方收没收下"的判据。
//
// 页面据此决定成功那一档写「已送达」还是「对方已应答」——
// 判据和文案共用同一个函数，不会出现"判据改了文案没跟"。
func HasBodyVerdict(preset string) bool {
	return strings.TrimSpace(preset) == PresetLarkBot
}

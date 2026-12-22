package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

func Timestamp(now time.Time) string {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return strconv.FormatInt(now.UTC().Unix(), 10)
}

// SignHMACSHA256 对 `时间戳 + "." + 报文体` 做 HMAC-SHA256。
//
// **eventID 是故意不参与签名的**——这样才与 Nexus 既有的签名口径一致
// （见 TestSignHMACSHA256 里那条"event id should not affect"断言）。
// 形参留着是为了调用处可读，但它不进 HMAC：两个不同 eventID 会算出同一个签名。
//
// 写在这里是因为这个形参已经骗过人一次：2026-09-15 的技术评审稿据此
// 写成了"对 时间戳 + 事件ID + 报文体 签"，与实现不符。
// 对外文档只能写「时间戳 + "." + 报文体」。
func SignHMACSHA256(secret, timestamp, eventID string, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(secret)))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(rawBody)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func SHA256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

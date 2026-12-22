package larkabee

import "strings"

// Limen 的重试耗尽兜底也是一条普通 AIMessage，不能当成操作摘要或成功回执。
// 只匹配完整的已知文案，不删除正常答复中引用或讨论的英文。
func isLimenInterruptedReply(reply string) bool {
	switch strings.TrimSpace(reply) {
	case `Your task was interrupted — the system is busy. Reply "Continue" to resume from where it stopped.`,
		"任务中途中断了，系统有点忙。回复「继续」即可接着刚才的进度往下做。":
		return true
	}
	return false
}

// 仅用于 Lark 展示，不修改模型上下文，也不改变重试、确认或写入流程。
func renderLarkInterruptedReply(reply, writeLinks string) string {
	base := strings.TrimSuffix(reply, approvalNotExecutedNotice)
	if !isLimenInterruptedReply(base) {
		return reply + writeLinks
	}
	notice := "本轮 AI 答复未完成，服务暂时繁忙。请稍后 @Abee 回复「继续」；涉及创建或修改时，请先核对是否已生效，避免重复提交。"
	if writeLinks != "" {
		notice = "以下为已核实的本轮改动；AI 的最终答复未完成。请先核对这些结果，避免重复提交。"
	}
	return notice + strings.TrimPrefix(reply, base) + writeLinks
}

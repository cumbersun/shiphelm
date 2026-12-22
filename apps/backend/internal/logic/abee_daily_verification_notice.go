package logic

// Links resolve object identity. Only the supplied checks can establish a
// source-scoped business status or schedule; make missing checks explicit to
// both generation and independent review, including historical replay inputs.
func abeeDailyVerificationNotice(checks []AbeeDailyCodriveCheck) string {
	notice := "对象链接不代表状态或排期已经核实。正式对象身份以同类型的稳定ID和正式编号object_no核对，object_title是独立的展示标题，标题正文可能包含其他编号或旧名称；不得把消息中的正式编号与标题文字直接比较后制造冲突。编号和ID匹配时不因标题不同报对象不一致；真实编号/ID不匹配仍保留具体冲突，未提供正式编号时不从标题猜编号。只使用 codrive_checks 中与该来源、对象及字段对应的本轮回执；字段未提供或核实失败时，保留群内说法并明确待核，不写成平台当前事实。"
	if len(checks) == 0 {
		return "本轮未提供 Codrive 当前状态或排期核实回执；材料中的平台状态属于来源说法，当前状态与差异尚待核实。" + notice
	}
	return notice
}

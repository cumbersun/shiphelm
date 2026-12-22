package larkabee

import "encoding/json"

// These are current Backend capability facts, not a grant to mutate any Task.
// Keeping them outside conversation memory avoids inferring product capability
// from an old reply or from a read-only tool's own restrictions.
func todoCompletionCapabilitiesBlock(doneConfigured bool) string {
	facts := struct {
		Source      string `json:"source"`
		PlainText   bool   `json:"plain_text_completes_task"`
		Manual      bool   `json:"manual_task_completion_supported"`
		ReadOnly    bool   `json:"todo_query_is_read_only"`
		Done        bool   `json:"done_reaction_configured_for_current_group"`
		Eligibility bool   `json:"task_eligibility_verified"`
		Note        string `json:"note"`
	}{Source: "Backend_current_config", Manual: true, ReadOnly: true, Done: doneConfigured, Note: "本轮能力事实替代历史回答中的能力推断。普通文字完成声明不直接修改Task，查询工具只读不等于产品仅能手工完成。Done配置不证明具体原消息、操作者或Task符合条件，不是写操作授权；资格与成功回执须另行核实。当前完成状态及实际完成时刻仍以远端回读为准，不能倒推历史或猜完成通道。"}
	b, _ := json.Marshal(facts)
	return "\n<lark_task_completion_capabilities>" + string(b) + "</lark_task_completion_capabilities>\n"
}

package logic

import (
	"encoding/json"
	"fmt"
)

const abeeDailySubmitToolName = "mcp_codrive_abee_daily_submit"

// The submitted arguments and the matching successful tool receipt must both
// appear in this one-shot run. Assistant prose is never a delivery.
func abeeDailyDeliveryFromSnapshot(messages []map[string]any) (string, error) {
	calls := map[string]any{}
	for _, message := range messages {
		if message["type"] != "ai" && message["type"] != "assistant" {
			continue
		}
		for _, raw := range anyToolCalls(message) {
			call, ok := raw.(map[string]any)
			if !ok || canonicalAbeeToolName(call["name"]) != abeeDailySubmitToolName {
				continue
			}
			id, _ := call["id"].(string)
			if id != "" {
				calls[id] = call["args"]
			}
		}
	}
	var delivered string
	accepted := 0
	for _, message := range messages {
		if message["type"] != "tool" || message["is_error"] == true {
			continue
		}
		id, _ := message["tool_call_id"].(string)
		args, ok := calls[id]
		if !ok || !abeeDailyAcceptedReceipt(message) {
			continue
		}
		body, err := json.Marshal(args)
		if err != nil || string(body) == "null" {
			return "", fmt.Errorf("Abee daily submitted invalid arguments")
		}
		accepted++
		if accepted > 1 {
			return "", fmt.Errorf("Abee daily submitted more than once")
		}
		delivered = string(body)
	}
	if delivered == "" {
		return "", fmt.Errorf("Abee daily run has no accepted submission")
	}
	return delivered, nil
}

func abeeDailyAcceptedReceipt(message map[string]any) bool {
	result, ok := abeeDailyLarkToolResult(message)
	if !ok {
		return false
	}
	receipt, ok := result.(map[string]any)
	return ok && receipt["accepted"] == true
}

package provider

import (
	"encoding/json"
	"unicode/utf8"
)

const maxContentBytes = 256 << 10

func boundedContent(text string) (string, bool) {
	end := min(len(text), maxContentBytes)
	for {
		for end < len(text) && end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		encoded, _ := json.Marshal(text[:end])
		if len(encoded) <= maxContentBytes {
			return text[:end], end < len(text)
		}
		// Escaped control characters can take six wire bytes each. Bound the
		// encoded value too, so one event remains below the batch/frame caps.
		end /= 2
	}
}

func codexToolEvent(item map[string]any, completed bool) map[string]any {
	data := map[string]any{"call_id": item["id"], "tool_name": item["type"]}
	if !completed {
		input := map[string]any{}
		for _, key := range []string{"command", "cwd", "changes"} {
			if value, ok := item[key]; ok {
				input[key] = value
			}
		}
		encoded, _ := json.Marshal(input)
		summary, _ := item["command"].(string)
		summary, _ = boundedContent(summary)
		if len(summary) > 4096 {
			end := 4096
			for !utf8.RuneStart(summary[end]) {
				end--
			}
			summary = summary[:end]
		}
		if len(encoded) > maxContentBytes {
			preview, _ := boundedContent(string(encoded))
			data["input"] = map[string]any{"preview": preview, "truncated": true}
		} else {
			data["input"] = input
		}
		data["summary"] = summary
		return data
	}
	output, ok := item["aggregatedOutput"].(string)
	if !ok {
		encoded, _ := json.Marshal(item["changes"])
		output = string(encoded)
	}
	output, truncated := boundedContent(output)
	status, _ := item["status"].(string)
	failed := status == "failed" || status == "declined"
	if exitCode, ok := item["exitCode"].(float64); ok && exitCode != 0 {
		failed = true
	}
	data["output"], data["truncated"], data["is_error"] = output, truncated, failed
	return data
}

func codexUsage(params map[string]any) map[string]any {
	source := params
	if usage, ok := source["tokenUsage"].(map[string]any); ok {
		source = usage
	}
	// Each Run is one turn. Use last-turn counters, not cumulative thread totals.
	if last, ok := source["last"].(map[string]any); ok {
		source = last
	}
	data := map[string]any{"model": params["model"]}
	for _, field := range [][2]string{{"input_tokens", "inputTokens"}, {"output_tokens", "outputTokens"}, {"cache_read_tokens", "cachedInputTokens"}, {"cache_write_tokens", "cacheWriteTokens"}} {
		value, ok := source[field[0]]
		if !ok {
			value, ok = source[field[1]]
		}
		if !ok {
			value = 0
		}
		data[field[0]] = value
	}
	return data
}

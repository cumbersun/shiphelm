package larkabee

import (
	"encoding/json"
	"strings"
)

// Remove presentation only. Accept a single complete object after an
// introduction, optionally fenced. Brackets in the introduction, another
// result, trailing commentary and damaged JSON remain invalid. The caller
// still validates the full typed contract, evidence and authorization.
func AgentJSONPayload(raw string) string {
	text := strings.TrimSpace(raw)
	if candidate, ok := introducedAgentJSONObject(text); ok {
		return candidate
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 3 {
		return text
	}
	opening := strings.TrimSpace(lines[0])
	if (opening == "```" || strings.EqualFold(opening, "```json")) && strings.TrimSpace(lines[len(lines)-1]) == "```" {
		return strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
	}
	return text
}

func introducedAgentJSONObject(text string) (string, bool) {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return "", false
	}
	prefix := strings.TrimSpace(text[:start])
	fenced := false
	if fence := strings.Index(prefix, "```"); fence >= 0 {
		marker := strings.TrimSpace(prefix[fence:])
		if marker != "```" && !strings.EqualFold(marker, "```json") {
			return "", false
		}
		prefix = strings.TrimSpace(prefix[:fence])
		fenced = true
	}
	if strings.ContainsAny(prefix, "{}[]`") {
		return "", false
	}
	decoder := json.NewDecoder(strings.NewReader(text[start:]))
	var object json.RawMessage
	if decoder.Decode(&object) != nil {
		return "", false
	}
	end := start + int(decoder.InputOffset())
	suffix := strings.TrimSpace(text[end:])
	if (fenced && suffix != "```") || (!fenced && suffix != "") {
		return "", false
	}
	return text[start:end], true
}

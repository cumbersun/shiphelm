package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Normalize Codex's label-based single-choice/free-text questions to the same
// local interaction channel as Cursor; provider wire responses remain distinct.
func codexQuestions(params map[string]any) (CursorExtension, map[string]any, error) {
	data, err := json.Marshal(params)
	if err != nil || len(data) > 32*1024 {
		return CursorExtension{}, nil, errors.New("Codex questions exceed display limit")
	}
	var request struct {
		ItemID     string `json:"itemId"`
		IsBlocking *bool  `json:"isBlocking"`
		Questions  []struct {
			ID       string `json:"id"`
			Header   string `json:"header"`
			Question string `json:"question"`
			IsOther  bool   `json:"isOther"`
			IsSecret bool   `json:"isSecret"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	if json.Unmarshal(data, &request) != nil || request.ItemID == "" {
		return CursorExtension{}, nil, errors.New("invalid Codex question")
	}
	ext := CursorExtension{IsBlocking: request.IsBlocking, ToolCallID: request.ItemID, Title: "Codex 需要你的回答"}
	for _, q := range request.Questions {
		question := CursorQuestion{ID: q.ID, Prompt: q.Question, AllowText: q.IsOther || len(q.Options) == 0, IsSecret: q.IsSecret}
		for i, o := range q.Options {
			question.Options = append(question.Options, CursorOption{ID: strconv.Itoa(i), Label: o.Label, Description: o.Description})
		}
		ext.Questions = append(ext.Questions, question)
	}
	data, _ = json.Marshal(ext)
	var details map[string]any
	_ = json.Unmarshal(data, &details)
	normalized, details, err := parseCursorExtension("codex/request_user_input", details)
	if err == nil && request.IsBlocking != nil {
		details["isBlocking"] = *request.IsBlocking
	}
	return normalized, details, err
}
func codexUserInput(ctx context.Context, input RunInput, state *processState, raw map[string]any) error {
	params, _ := raw["params"].(map[string]any)
	state.stdinMu.Lock()
	thread, turn := state.threadID, state.turnID
	state.stdinMu.Unlock()
	if thread == "" || turn == "" || params["threadId"] != thread || params["turnId"] != turn {
		return codexWriteError(state, raw["id"], -32602, "user input thread/turn mismatch")
	}
	ext, details, err := codexQuestions(params)
	if err != nil {
		return codexWriteError(state, raw["id"], -32602, err.Error())
	}
	response := InteractionResponse{Outcome: "cancelled"}
	if input.RequestInteraction != nil && ctx.Err() == nil && !state.codexStopped.Load() {
		if r, err := input.RequestInteraction(ctx, "codex/request_user_input", details); err == nil && validateInteractionResponse("codex/request_user_input", details, r) == nil {
			response = r
		}
	}
	// A resolved request or stopped turn must never receive a late answer.
	if ctx.Err() != nil || state.codexStopped.Load() {
		return ctx.Err()
	}
	answers := map[string]any{}
	if response.Outcome == "answered" {
		questions := map[string]CursorQuestion{}
		for _, q := range ext.Questions {
			questions[q.ID] = q
		}
		for _, a := range response.Answers {
			values := []string{}
			if a.Text != "" {
				values = append(values, a.Text)
			} else {
				for _, id := range a.SelectedOptionIDs {
					for _, o := range questions[a.QuestionID].Options {
						if o.ID == id {
							values = append(values, o.Label)
						}
					}
				}
			}
			answers[a.QuestionID] = map[string]any{"answers": values}
		}
	}
	// Native schema uses an empty answer map for skipped/cancelled input, not a
	// Cursor outcome or a permission grant.
	return codexWriteResponse(state, raw["id"], map[string]any{"answers": answers})
}

// Secret answers stay on localhost and provider stdin; never persist them in
// the platform event audit. The UI still records that a response was supplied.
func InteractionAuditResponse(kind string, details map[string]any, response InteractionResponse) InteractionResponse {
	if kind != "codex/request_user_input" {
		return response
	}
	var ext CursorExtension
	data, _ := json.Marshal(details)
	_ = json.Unmarshal(data, &ext)
	secret := map[string]bool{}
	for _, q := range ext.Questions {
		secret[q.ID] = q.IsSecret
	}
	copy := response
	copy.Answers = append([]CursorAnswer(nil), response.Answers...)
	for i, a := range copy.Answers {
		if secret[a.QuestionID] {
			copy.Answers[i].Text = "[已隐藏]"
			copy.Answers[i].SelectedOptionIDs = nil
		}
	}
	return copy
}
func codexExtensionNotification(ctx context.Context, sink EventSink, state *processState, method string, params map[string]any) (bool, error) {
	kind := ""
	details := map[string]any{}
	item, _ := params["item"].(map[string]any)
	switch method {
	case "turn/plan/updated":
		kind = "codex/plan_progress"
		details["explanation"] = params["explanation"]
		todos := []any{}
		rows, _ := params["plan"].([]any)
		for i, row := range rows {
			step, _ := row.(map[string]any)
			status, _ := step["status"].(string)
			if status == "inProgress" {
				status = "in_progress"
			}
			todos = append(todos, map[string]any{"id": strconv.Itoa(i), "content": step["step"], "status": status})
		}
		details["todos"] = todos
	case "item/plan/delta":
		kind = "codex/plan_text"
		details["itemId"] = params["itemId"]
		details["delta"] = params["delta"]
	case "item/started", "item/completed":
		details["itemId"] = item["id"]
		details["completed"] = method == "item/completed"
		switch item["type"] {
		case "plan":
			kind = "codex/plan_text"
			details["plan"] = item["text"]
		case "collabAgentToolCall", "collabToolCall":
			kind = "codex/task"
			for _, key := range []string{"tool", "status", "prompt", "model", "receiverThreadIds", "receiverThreadId", "newThreadId", "agentsStates", "agentStatus"} {
				if item[key] != nil {
					details[key] = item[key]
				}
			}
		case "imageGeneration":
			kind = "codex/generate_image"
			for _, key := range []string{"status", "revisedPrompt", "savedPath", "fileId", "failure"} {
				if item[key] != nil {
					details[key] = item[key]
				}
			}
			if method == "item/completed" && item["status"] == "completed" && firstCodexString(item, "savedPath") == "" {
				if encoded := firstCodexString(item, "result"); encoded != "" {
					path, err := saveCodexGeneratedImage(state.workspace, encoded)
					if err != nil {
						details["previewError"] = "图片数据无法预览：" + err.Error()
					} else {
						details["savedPath"] = path
					}
				}
			}
		default:
			return false, nil
		}
	default:
		return false, nil
	}
	data, _ := json.Marshal(details)
	if len(data) > maxContentBytes {
		// Keep progress metadata usable without putting unbounded provider payloads
		// in the outbox. Text fields are truncated individually; large subagent maps
		// get an explicit summary rather than failing the Run.
		for key, value := range details {
			if text, ok := value.(string); ok {
				details[key], _ = boundedContent(text)
			}
		}
		data, _ = json.Marshal(details)
		if len(data) > maxContentBytes {
			details = map[string]any{"itemId": details["itemId"], "status": details["status"], "completed": details["completed"], "truncated": true}
		}
	}
	return true, emitMap(ctx, sink, protocol.EventDiagnostic, "codex.extension", map[string]any{"method": kind, "details": details})
}
func saveCodexGeneratedImage(workspace, encoded string) (string, error) {
	if len(encoded) > 14<<20 {
		return "", errors.New("超过 10 MB 限制")
	}
	if strings.HasPrefix(encoded, "data:") {
		_, value, ok := strings.Cut(encoded, ",")
		if !ok {
			return "", errors.New("无效图片数据")
		}
		encoded = value
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > 10<<20 {
		return "", errors.New("无效图片数据")
	}
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}[http.DetectContentType(data)]
	if ext == "" {
		return "", errors.New("不支持的图片格式")
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", errors.New("工作目录不可用")
	}
	defer root.Close()
	dir := ".codrive-generated-images"
	if err = root.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", errors.New("无法保存图片")
	}
	name := filepath.Join(dir, fmt.Sprintf("%x%s", sha256.Sum256(data), ext))
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return filepath.Join(workspace, name), nil
	}
	if err != nil {
		return "", errors.New("无法保存图片")
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return "", errors.New("无法保存图片")
	}
	return filepath.Join(workspace, name), nil
}

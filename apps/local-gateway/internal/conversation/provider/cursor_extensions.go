package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Cursor extensions are UI state, never platform work-item state or tool grants.
type CursorTodo struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Status  string `json:"status"`
}
type CursorOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}
type CursorQuestion struct {
	ID            string         `json:"id"`
	Prompt        string         `json:"prompt"`
	Options       []CursorOption `json:"options"`
	AllowMultiple bool           `json:"allowMultiple,omitempty"`
	AllowText     bool           `json:"allowText,omitempty"`
	IsSecret      bool           `json:"isSecret,omitempty"`
}
type CursorExtension struct {
	IsBlocking *bool            `json:"isBlocking,omitempty"`
	ToolCallID string           `json:"toolCallId"`
	Title      string           `json:"title,omitempty"`
	Questions  []CursorQuestion `json:"questions,omitempty"`
	Name       string           `json:"name,omitempty"`
	Overview   string           `json:"overview,omitempty"`
	Plan       string           `json:"plan,omitempty"`
	Todos      []CursorTodo     `json:"todos,omitempty"`
	Merge      bool             `json:"merge"`
	Phases     []struct {
		Name  string       `json:"name"`
		Todos []CursorTodo `json:"todos"`
	} `json:"phases,omitempty"`
	Description  string          `json:"description,omitempty"`
	Prompt       string          `json:"prompt,omitempty"`
	SubagentType json.RawMessage `json:"subagentType,omitempty"`
	AgentID      string          `json:"agentId,omitempty"`
	Model        string          `json:"model,omitempty"`
	DurationMS   *int64          `json:"durationMs,omitempty"`
	FilePath     string          `json:"filePath,omitempty"`
}
type CursorAnswer struct {
	QuestionID        string   `json:"questionId"`
	SelectedOptionIDs []string `json:"selectedOptionIds,omitempty"`
	Text              string   `json:"text,omitempty"`
}
type InteractionResponse struct {
	Outcome string         `json:"outcome"`
	Answers []CursorAnswer `json:"answers,omitempty"`
	Reason  string         `json:"reason,omitempty"`
}

func cursorExtensionMethod(method string) bool {
	switch method {
	case "cursor/update_todos", "cursor/task", "cursor/generate_image", "cursor/ask_question", "cursor/create_plan":
		return true
	}
	return false
}
func cursorInteractive(method string) bool {
	return method == "cursor/ask_question" || method == "cursor/create_plan"
}
func providerInteractive(method string) bool {
	return cursorInteractive(method) || method == "codex/request_user_input"
}

func parseCursorExtension(method string, params map[string]any) (CursorExtension, map[string]any, error) {
	var ext CursorExtension
	data, err := json.Marshal(params)
	if err != nil || len(data) > 32*1024 {
		return ext, nil, errors.New("Cursor extension exceeds display limit")
	}
	if err = json.Unmarshal(data, &ext); err != nil || ext.ToolCallID == "" {
		return ext, nil, errors.New("invalid Cursor extension")
	}
	validTodos := func(todos []CursorTodo) bool {
		seen := map[string]bool{}
		for _, todo := range todos {
			if todo.ID == "" || seen[todo.ID] || todo.Content == "" {
				return false
			}
			seen[todo.ID] = true
			switch todo.Status {
			case "pending", "in_progress", "completed", "cancelled":
			default:
				return false
			}
		}
		return true
	}
	if !validTodos(ext.Todos) {
		return ext, nil, errors.New("invalid Cursor todos")
	}
	for _, phase := range ext.Phases {
		if !validTodos(phase.Todos) {
			return ext, nil, errors.New("invalid Cursor plan phase")
		}
	}
	if method == "cursor/create_plan" && ext.Plan == "" {
		return ext, nil, errors.New("empty Cursor plan")
	}
	if method == "cursor/ask_question" || method == "codex/request_user_input" {
		if len(ext.Questions) == 0 {
			return ext, nil, errors.New("empty Cursor questions")
		}
		seen := map[string]bool{}
		for _, q := range ext.Questions {
			if q.ID == "" || seen[q.ID] || q.Prompt == "" || (len(q.Options) == 0 && !(method == "codex/request_user_input" && q.AllowText)) {
				return ext, nil, errors.New("invalid Cursor question")
			}
			seen[q.ID] = true
			options := map[string]bool{}
			for _, o := range q.Options {
				if o.ID == "" || options[o.ID] || o.Label == "" {
					return ext, nil, errors.New("invalid Cursor option")
				}
				options[o.ID] = true
			}
		}
	}
	data, _ = json.Marshal(ext)
	var details map[string]any
	_ = json.Unmarshal(data, &details)
	return ext, details, nil
}

// Validate against the original options, not browser-supplied question definitions.
func validateInteractionResponse(kind string, details map[string]any, response InteractionResponse) error {
	if !providerInteractive(kind) {
		return errors.New("not an interactive request")
	}
	if len(response.Reason) > 4096 {
		return errors.New("reason too long")
	}
	if response.Outcome == "cancelled" {
		if len(response.Answers) > 0 {
			return errors.New("unexpected answers")
		}
		return nil
	}
	if kind == "cursor/create_plan" {
		if (response.Outcome == "accepted" || response.Outcome == "rejected") && len(response.Answers) == 0 {
			return nil
		}
		return errors.New("invalid plan decision")
	}
	if response.Outcome == "skipped" && len(response.Answers) == 0 {
		return nil
	}
	if response.Outcome != "answered" {
		return errors.New("invalid question decision")
	}
	ext, _, err := parseCursorExtension(kind, details)
	if err != nil {
		return err
	}
	if len(response.Answers) != len(ext.Questions) {
		return errors.New("answer every question")
	}
	questions := map[string]CursorQuestion{}
	for _, q := range ext.Questions {
		questions[q.ID] = q
	}
	seen := map[string]bool{}
	for _, answer := range response.Answers {
		q, ok := questions[answer.QuestionID]
		if answer.Text != "" {
			if kind != "codex/request_user_input" || !ok || seen[q.ID] || !q.AllowText || len(answer.SelectedOptionIDs) != 0 || len(answer.Text) > 8192 {
				return errors.New("invalid free-text answer")
			}
			seen[q.ID] = true
			continue
		}
		if !ok || seen[q.ID] || len(answer.SelectedOptionIDs) == 0 || (!q.AllowMultiple && len(answer.SelectedOptionIDs) != 1) {
			return errors.New("invalid question answer")
		}
		seen[q.ID] = true
		options := map[string]bool{}
		for _, o := range q.Options {
			options[o.ID] = true
		}
		for _, id := range answer.SelectedOptionIDs {
			if !options[id] {
				return errors.New("invalid selected option")
			}
			delete(options, id)
		}
	}
	return nil
}
func cursorInteraction(ctx context.Context, input RunInput, state *processState, raw map[string]any, details map[string]any) {
	method, _ := raw["method"].(string)
	response := InteractionResponse{Outcome: "cancelled"}
	if input.RequestInteraction != nil && ctx.Err() == nil {
		if value, err := input.RequestInteraction(ctx, method, details); err == nil && validateInteractionResponse(method, details, value) == nil {
			response = value
		}
	}
	cp := state.cursor
	cp.mu.Lock()
	defer cp.mu.Unlock()
	if cp.stopped.Load() || ctx.Err() != nil {
		response = InteractionResponse{Outcome: "cancelled"}
	}
	_ = codexWriteResponse(state, raw["id"], map[string]any{"outcome": response})
}
func cursorProgress(ctx context.Context, sink EventSink, state *processState, raw map[string]any, ext CursorExtension, details map[string]any) error {
	method, _ := raw["method"].(string)
	if err := emitCursor(ctx, sink, protocol.EventDiagnostic, "cursor.extension", map[string]any{"method": method, "details": details}); err != nil {
		return err
	}
	// Some CLI releases send these nonblocking notifications via extMethod (with
	// an ID). Acknowledge them without granting tool access or re-executing work.
	if raw["id"] != nil {
		outcome := map[string]any{}
		switch method {
		case "cursor/update_todos":
			outcome = map[string]any{"outcome": "accepted", "todos": ext.Todos}
		case "cursor/task":
			outcome = map[string]any{"outcome": "completed", "agentId": ext.AgentID, "durationMs": ext.DurationMS}
		case "cursor/generate_image":
			if ext.FilePath != "" {
				outcome = map[string]any{"outcome": "generated", "filePath": ext.FilePath}
			} else {
				outcome = map[string]any{"outcome": "rejected", "reason": "No image path supplied"}
			}
		default:
			return fmt.Errorf("unsupported progress extension %s", method)
		}
		return codexWriteResponse(state, raw["id"], map[string]any{"outcome": outcome})
	}
	return nil
}

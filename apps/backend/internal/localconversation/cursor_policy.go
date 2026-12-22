package localconversation

import (
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

var ErrCursorBetaUnsupported = errors.New("Cursor 暂不支持图片和本地文件引用；请移除后重试或切换到 Codex")

func checkCursorRequest(provider string, in CreateMessageRunInput) error {
	if provider != "cursor" {
		return nil
	}
	agent := in.RequestContext.Agent
	if len(agent) == 0 {
		agent = in.AgentSnapshot
	}
	if _, err := protocol.NormalizePermissionMode(PermissionMode(agent)); err != nil {
		return err
	}
	var meta struct {
		Selection RequestSelection `json:"selection"`
	}
	_ = json.Unmarshal(in.RequestContext.Meta, &meta)
	selection := meta.Selection
	if len(selection.Images) > 0 || len(in.RequestContext.Images) > 0 {
		return ErrCursorBetaUnsupported
	}
	for _, refs := range []json.RawMessage{in.LocalSkillRefs, in.FileRefs} {
		var values []any
		if len(refs) > 0 && (json.Unmarshal(refs, &values) != nil || len(values) > 0) {
			return ErrCursorBetaUnsupported
		}
	}
	return nil
}

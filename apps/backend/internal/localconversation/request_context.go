package localconversation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strings"
)

// RequestSelection contains resource IDs and display-only mention positions.
// Clients cannot supply privileged instruction snapshots.
type SkillMention struct {
	SkillID string `json:"skill_id"`
	// Offset is a UTF-16 code-unit offset in the unmodified message content.
	Offset int `json:"offset"`
}

type RequestSelection struct {
	ExcludedWorkflowAgentIDs []string            `json:"excluded_workflow_agent_ids,omitempty"`
	ExcludedWorkflowSkillIDs []string            `json:"excluded_workflow_skill_ids,omitempty"`
	SkillMentions            []SkillMention      `json:"skill_mentions,omitempty"`
	PermissionMode           string              `json:"permission_mode,omitempty"`
	MaterialIDs              []string            `json:"material_ids,omitempty"`
	AgentID                  string              `json:"agent_id,omitempty"`
	SkillIDs                 []string            `json:"skill_ids,omitempty"`
	Images                   []protocol.ImageRef `json:"images,omitempty"`
}
type InstructionSnapshot struct {
	// SkillIDs is resolved server-side from the Agent's enabled bindings.
	SkillIDs []string           `json:"skill_ids,omitempty"`
	Package  *protocol.SkillRef `json:"package,omitempty"`
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Version  string             `json:"version"`
	Content  string             `json:"content"`
	Digest   string             `json:"digest"`
}
type PreparedRequestContext struct {
	Workflow *WorkflowRunContext
	Skills   []protocol.SkillRef
	Prompt   string
	Meta     json.RawMessage
	Agent    json.RawMessage
	Images   []protocol.ImageRef
}
type InstructionResolver func(context.Context, string, string) (InstructionSnapshot, error)

var ErrImageBinding = errors.New("image gateway binding mismatch")
var ErrTooManySkills = errors.New("at most 8 unique skills including agent dependencies")
var ErrAgentSkillUnavailable = errors.New("agent skill unavailable")
var ErrContextForbidden = errors.New("resource forbidden")
var ErrContextInactive = errors.New("resource inactive or deleted")
var ErrSkillPackageMissing = errors.New("skill package missing")
var ErrSkillPackageInvalid = errors.New("skill package invalid")
var ErrSkillPackageRead = errors.New("skill package read failed")

// The caller authorizes each ID. Agent instructions are frozen in the prompt;
// selected Skills freeze an immutable package reference and actual ZIP digest.
func ResolveRequestContext(ctx context.Context, content string, selection RequestSelection, resolve InstructionResolver) (result PreparedRequestContext, err error) {
	mode, err := protocol.NormalizePermissionMode(selection.PermissionMode)
	if err != nil {
		return result, err
	}
	selection.PermissionMode = mode
	defer func() {
		if err != nil {
			return
		}
		var agent map[string]any
		_ = json.Unmarshal(result.Agent, &agent)
		if agent == nil {
			agent = map[string]any{}
		}
		agent["execution_permission_mode"] = mode
		result.Agent, _ = json.Marshal(agent)
		var meta map[string]any
		_ = json.Unmarshal(result.Meta, &meta)
		if meta == nil {
			meta = map[string]any{}
		}
		meta["selection"] = selection
		result.Meta, _ = json.Marshal(meta)
	}()
	result = PreparedRequestContext{Prompt: content, Meta: json.RawMessage(`{}`)}
	if len(selection.Images) > protocol.MaxRequestImages {
		return result, errors.New("too many images")
	}
	for _, ref := range selection.Images {
		if err := ref.Validate(); err != nil {
			return result, err
		}
	}
	result.Images = selection.Images
	if len(selection.Images) > 0 {
		result.Meta, _ = json.Marshal(map[string]any{"images": selection.Images})
	}
	if selection.AgentID == "" && len(selection.SkillIDs) == 0 {
		return result, nil
	}
	if resolve == nil {
		return result, errors.New("request context unavailable")
	}
	var agent *InstructionSnapshot
	skills := []InstructionSnapshot{}
	var prompt strings.Builder
	appendInstruction := func(kind, id string) (InstructionSnapshot, error) {
		if id == "" || len(id) > 128 {
			return InstructionSnapshot{}, errors.New("invalid resource ID")
		}
		snapshot, err := resolve(ctx, kind, id)
		if err != nil {
			return snapshot, err
		}
		if kind == "skill" {
			if snapshot.Package == nil {
				return snapshot, ErrSkillPackageMissing
			}
			if snapshot.Package.SkillID != id {
				return snapshot, errors.New("skill package binding mismatch")
			}
			if err := snapshot.Package.ValidatePackage(); err != nil {
				return snapshot, err
			}
			snapshot.Version, snapshot.Digest = snapshot.Package.Version, snapshot.Package.Digest
			snapshot.Content = ""
			result.Skills = append(result.Skills, *snapshot.Package)
			return snapshot, nil
		}
		if strings.TrimSpace(snapshot.Content) == "" || len(snapshot.Content) > 128*1024 || prompt.Len()+len(snapshot.Content) > 256*1024 {
			return snapshot, ErrContextInactive
		}
		digest := sha256.Sum256([]byte(snapshot.Content))
		snapshot.Digest = hex.EncodeToString(digest[:])
		prompt.WriteString("\n## Selected " + kind + ": " + snapshot.Name + "\n" + snapshot.Content + "\n")
		return snapshot, nil
	}
	if selection.AgentID != "" {
		snapshot, err := appendInstruction("agent", selection.AgentID)
		if err != nil {
			return result, err
		}
		agent = &snapshot
		result.Agent, _ = json.Marshal(snapshot)
	}
	seen := map[string]bool{}
	dependencies := map[string]bool{}
	ids := append([]string(nil), selection.SkillIDs...)
	if agent != nil {
		ids = append(ids, agent.SkillIDs...)
		for _, id := range agent.SkillIDs {
			dependencies[id] = true
		}
	}
	unique := []string{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) > 8 {
		return result, ErrTooManySkills
	}
	for _, id := range unique {
		snapshot, err := appendInstruction("skill", id)
		if err != nil {
			if dependencies[id] {
				return result, errors.Join(ErrAgentSkillUnavailable, err)
			}
			return result, err
		}
		skills = append(skills, snapshot)
	}
	if strings.TrimSpace(content) != "" {
		prompt.WriteString("\n## Current user request\n" + content)
	}
	result.Prompt = prompt.String()
	// Store names and versions with the user message, not instruction bodies.
	if agent != nil {
		copy := *agent
		copy.Content = ""
		agent = &copy
	}
	for i := range skills {
		skills[i].Content = ""
	}
	result.Meta, _ = json.Marshal(map[string]any{"agent": agent, "skills": skills, "images": selection.Images, "selection": selection})
	return result, nil
}

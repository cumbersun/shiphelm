package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoMembershipReader interface {
	Status(context.Context, string, string, string, time.Time, time.Duration) (repo.AbeeGroupMembershipStatus, error)
}

type abeeTodoBindingReader interface {
	Scope(context.Context, string) (string, error)
	AutoRequirements(context.Context, string) ([]repo.AbeeAutoRequirement, error)
}

type AbeeTodoGroupContext struct {
	ChatID               string
	GroupScope           string
	GroupRequirement     *AbeeDailyGroupRequirement
	MembershipGeneration int
}

// BuildAbeeTodoEvidenceForGroup carries the observed membership generation
// into the agent input so submission and execution can reject a changed group.
func BuildAbeeTodoEvidenceForGroup(input AbeeTodoEvidenceInput, group AbeeTodoGroupContext) (AbeeTodoEvidence, error) {
	if group.ChatID == "" || group.ChatID != input.ChatID || group.MembershipGeneration < 1 {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO evidence has missing or cross-group membership")
	}
	input.GroupScope = group.GroupScope
	input.GroupRequirement = group.GroupRequirement
	var dropped []string
	input, dropped = sanitizeAbeeTodoContext(input)
	logAbeeTodoDroppedContext(input.ChatID, dropped)
	evidence, err := BuildAbeeTodoEvidence(input)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	evidence.MembershipGeneration = group.MembershipGeneration
	return evidence, nil
}

// RequireAbeeTodoGroupGeneration is the guard for accepting an agent result
// and, separately, for acting on a queued item. A rejoin starts a new group
// generation, so an old run cannot continue after bot membership changes.
func RequireAbeeTodoGroupGeneration(ctx context.Context, membership abeeTodoMembershipReader, environment, appID string, evidence AbeeTodoEvidence, now time.Time, maxAge time.Duration) error {
	return requireAbeeTodoGroupGeneration(ctx, membership, environment, appID, evidence.ChatID, evidence.MembershipGeneration, now, maxAge)
}

// RequireAbeeTodoItemGroupGeneration repeats the same guard immediately before
// a queued Lark side effect. The persisted generation is not a permanent grant.
func RequireAbeeTodoItemGroupGeneration(ctx context.Context, membership abeeTodoMembershipReader, item repo.AbeeTodoItem, now time.Time, maxAge time.Duration) error {
	return requireAbeeTodoGroupGeneration(ctx, membership, item.Environment, item.AppID, item.ChatID, item.MembershipGeneration, now, maxAge)
}

func requireAbeeTodoGroupGeneration(ctx context.Context, membership abeeTodoMembershipReader, environment, appID, chatID string, generation int, now time.Time, maxAge time.Duration) error {
	if membership == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || generation < 1 || now.IsZero() || maxAge <= 0 {
		return fmt.Errorf("Abee TODO group generation requires exact evidence and scope")
	}
	status, err := membership.Status(ctx, environment, appID, chatID, now, maxAge)
	if err != nil {
		return fmt.Errorf("recheck Abee TODO group membership: %w", err)
	}
	if status.State != repo.AbeeGroupJoined || status.Generation != generation {
		return fmt.Errorf("Abee TODO group membership changed or expired")
	}
	return nil
}

// LoadAbeeTodoGroupContext authorizes reading only a currently joined group.
// A unique live auto binding supplies a default referent; ambiguous or missing
// bindings never suppress an otherwise explicit TODO or invent a REQ number.
func LoadAbeeTodoGroupContext(ctx context.Context, membership abeeTodoMembershipReader, binding abeeTodoBindingReader, environment, appID, chatID string, now time.Time, maxAge time.Duration) (AbeeTodoGroupContext, error) {
	if membership == nil || binding == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || now.IsZero() || maxAge <= 0 {
		return AbeeTodoGroupContext{}, fmt.Errorf("Abee TODO group context requires membership, binding and exact scope")
	}
	status, err := membership.Status(ctx, environment, appID, chatID, now, maxAge)
	if err != nil {
		return AbeeTodoGroupContext{}, fmt.Errorf("check Abee group membership: %w", err)
	}
	if status.State != repo.AbeeGroupJoined || status.Generation < 1 {
		return AbeeTodoGroupContext{}, fmt.Errorf("Abee TODO group membership is not freshly joined")
	}
	scope, err := binding.Scope(ctx, chatID)
	if err != nil {
		return AbeeTodoGroupContext{}, fmt.Errorf("read Abee group binding scope: %w", err)
	}
	result := AbeeTodoGroupContext{ChatID: chatID, GroupScope: scope, MembershipGeneration: status.Generation}
	switch scope {
	case "unbound", "other_binding":
		return result, nil
	case "auto_requirement":
		requirements, err := binding.AutoRequirements(ctx, chatID)
		if err != nil {
			return AbeeTodoGroupContext{}, fmt.Errorf("read Abee group requirement: %w", err)
		}
		if len(requirements) != 1 {
			result.GroupScope = "auto_requirement_unresolved"
			return result, nil
		}
		req := requirements[0]
		if strings.TrimSpace(req.ID) == "" || strings.TrimSpace(req.No) == "" || strings.TrimSpace(req.Title) == "" {
			return AbeeTodoGroupContext{}, fmt.Errorf("Abee group requirement lacks verified identity")
		}
		result.GroupRequirement = &AbeeDailyGroupRequirement{ID: req.ID, No: req.No, Title: req.Title}
		return result, nil
	default:
		return AbeeTodoGroupContext{}, fmt.Errorf("Abee group has unknown binding scope")
	}
}

package logic

import (
	"context"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
)

func feedbackEvaluationRole(kind string) string {
	if kind == "suggestion" {
		return "PD"
	}
	if kind == "issue" {
		return "QC"
	}
	return ""
}

func feedbackNodeRole(row *repo.FeedbackTicketRecord) string {
	if row.CurrentStep == "acceptance" {
		return "" // The creator hands off; PD/QC starts at the processing node.
	}
	return map[string]string{"suggestion_evaluation": "PD", "issue_evaluation": "QC", "issue_processing": "QC", "ts_confirmation": "TS", "ts_review": "TSCHECK"}[row.CurrentStep]
}

// Only creation takes a resource-pool snapshot; editing business attributes
// later must not silently replace assigned participants or watchers.
func feedbackInitialParticipants(ctx context.Context, pool interface {
	ListPeople(context.Context, repo.ResourcePoolPeopleQuery) (repo.ResourcePoolPeopleResult, error)
	DefaultTSCheckUser(context.Context) (string, error)
}, request FeedbackCreateRequest, actor string) ([]FeedbackParticipantInput, error) {
	role := feedbackEvaluationRole(request.FeedbackType)
	if role == "" || pool == nil {
		return nil, ErrFeedbackActionRequest
	}
	if err := validateFeedbackParticipants(request.Participants); err != nil {
		return nil, err
	}
	people := []FeedbackParticipantInput{}
	seen := map[string]bool{}
	add := func(role, user string) {
		key := role + ":" + user
		if !seen[key] {
			people = append(people, FeedbackParticipantInput{RoleCode: role, UserID: user})
			seen[key] = true
		}
	}
	add("TS", actor)
	for _, person := range request.Participants {
		if person.RoleCode != role && person.RoleCode != "TS" && person.RoleCode != "TSCheck" && person.RoleCode != "PMO" && person.RoleCode != "WATCHER" {
			return nil, ErrFeedbackActionRequest
		}
		add(person.RoleCode, person.UserID)
	}
	// PRD temporary policy: Kina is the default reviewer for every space and
	// feedback type. Explicit participants retain their existing override semantics.
	hasReviewer := false
	for _, person := range people {
		hasReviewer = hasReviewer || person.RoleCode == "TSCheck"
	}
	if !hasReviewer {
		userID, err := pool.DefaultTSCheckUser(ctx)
		if errors.Is(err, repo.ErrFeedbackDefaultTSCheckUnavailable) {
			return nil, feedbackFieldError("participants", "默认 TS Check 人员 Kina-TS-RDJ 不可用，请联系管理员")
		}
		if err != nil {
			return nil, err
		}
		add("TSCheck", userID)
	}
	ids := []string{request.BusinessID}
	selected := map[string]bool{request.BusinessID: true}
	collaborators := map[string]bool{}
	for _, id := range request.Attributes.CollaborationBusinessIDs {
		collaborators[id] = true
		if !selected[id] {
			ids = append(ids, id)
			selected[id] = true
		}
	}
	matches, err := pool.ListPeople(ctx, repo.ResourcePoolPeopleQuery{SpaceID: request.SpaceID, BusinessIDs: ids})
	if err != nil {
		return nil, err
	}
	// Select each duty independently: explicit input, selected module, then the
	// nearest business Owner returned by the feedback resource-pool reader.
	for _, duty := range []string{role, "PMO"} {
		found := false
		for _, p := range people {
			if p.RoleCode == duty {
				found = true
			}
		}
		for _, ownerOnly := range []bool{false, true} {
			if found {
				break
			}
			for _, p := range matches.List {
				if p.Role == nil || !strings.EqualFold(*p.Role, duty) {
					continue
				}
				for _, business := range p.Businesses {
					if business.ID != request.BusinessID {
						continue
					}
					moduleMatch := request.Attributes.BusinessModuleID != "" && p.Module != nil && p.Module.ID == request.Attributes.BusinessModuleID && p.Module.BusinessID == request.BusinessID
					if (!ownerOnly && moduleMatch) || (ownerOnly && business.IsOwner) {
						add(duty, p.UserID)
						found = true
					}
				}
			}
		}
	}
	for _, person := range matches.List {
		if person.Role == nil {
			continue
		}
		for _, business := range person.Businesses {
			if collaborators[business.ID] && strings.EqualFold(*person.Role, role) {
				add("WATCHER", person.UserID)
			}
		}
	}

	return people, validateFeedbackParticipants(people)
}

// PMO and watcher relations grant read access to progress, not business writes
// or node duties, including in legacy demonstration spaces.
func feedbackWatcherOnly(people []repo.FeedbackParticipantRecord, actor string) bool {
	watcher := false
	for _, person := range people {
		if person.UserID != actor {
			continue
		}
		if !strings.EqualFold(person.RoleCode, "WATCHER") && !strings.EqualFold(person.RoleCode, "PMO") {
			return false
		}
		watcher = true
	}
	return watcher
}

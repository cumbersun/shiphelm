package logic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type feedbackAdminSpaceScope struct {
	repo.BusinessScopeRepo
	spaces []string
	err    error
	calls  int
}

func (s *feedbackAdminSpaceScope) GetAllSpaceIDs(context.Context) ([]string, error) {
	s.calls++
	return s.spaces, s.err
}

func TestFeedbackQueryAcceptsAuthenticatedAdminBypass(t *testing.T) {
	for _, test := range []struct {
		name        string
		user        string
		permissions map[string]any
		spaces      []string
		repoErr     error
		wantCalls   int
		wantError   bool
		wantEmpty   bool
	}{
		{"admin middleware bypass", "admin", map[string]any{"is_system_admin": true, "admin_bypass": true}, []string{"space-a", "space-b"}, nil, 1, false, false},
		{"anonymous admin flag", "", map[string]any{"is_system_admin": true}, []string{"space-a"}, nil, 0, true, false},
		{"member missing scope", "member", map[string]any{}, []string{"space-a"}, nil, 0, true, false},
		{"space admin missing scope", "member", map[string]any{"is_space_admin": true}, []string{"space-a"}, nil, 0, true, false},
		{"member foreign scope", "member", map[string]any{"authorized_space_ids": []string{"space-b"}}, []string{"space-a"}, nil, 0, false, true},
		{"explicit admin scope remains restricted", "admin", map[string]any{"is_system_admin": true, "authorized_space_ids": []string{"space-b"}}, []string{"space-a"}, nil, 0, false, true},
		{"explicit empty scope remains denied", "admin", map[string]any{"is_system_admin": true, "authorized_space_ids": []string{}}, []string{"space-a"}, nil, 0, false, true},
		{"malformed admin scope", "admin", map[string]any{"is_system_admin": true, "authorized_space_ids": "space-a"}, []string{"space-a"}, nil, 0, true, false},
		{"admin space repository failure", "admin", map[string]any{"is_system_admin": true}, nil, errors.New("scope unavailable"), 1, true, false},
		{"admin cannot access missing space", "admin", map[string]any{"is_system_admin": true}, []string{"space-b"}, nil, 1, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, test.user)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, test.permissions)
			scope := &feedbackAdminSpaceScope{spaces: test.spaces, err: test.repoErr}
			l := NewSearchQueryLogic(ctx, &svc.ServiceContext{BusinessScopeRepo: scope})
			condition, args, err := l.buildFeedbackSpaceScope(&QuerySearchRequest{Entity: "feedback", SpaceID: "space-a"})
			if (err != nil) != test.wantError || scope.calls != test.wantCalls {
				t.Fatalf("error=%v scope calls=%d", err, scope.calls)
			}
			if test.repoErr != nil && !errors.Is(err, test.repoErr) {
				t.Fatalf("repository error concealed: %v", err)
			}
			if err != nil {
				return
			}
			if test.wantEmpty {
				if condition != "1 = 0" || len(args) != 0 {
					t.Fatalf("scope widened: %s %v", condition, args)
				}
			} else if sql := renderExecutableSQL(condition, args); !strings.Contains(sql, "space-a") || strings.Contains(sql, "space-b") {
				t.Fatalf("requested space not respected: %s", sql)
			}
		})
	}
}

func TestFeedbackAdminBypassReadsExistingTicketAndNode(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true, "admin_bypass": true})
	scope := &feedbackAdminSpaceScope{spaces: []string{"space-a"}}
	ticket := &repo.FeedbackTicketRecord{ID: "ticket", SpaceID: "space-a", FeedbackType: "suggestion", Stage: "pending_acceptance"}
	service := &svc.ServiceContext{BusinessScopeRepo: scope, FeedbackRepo: &feedbackAuditReader{ticket: ticket}}
	if row, err := readAuthorizedFeedback(ctx, service, "ticket"); err != nil || row != ticket {
		t.Fatalf("admin detail denied: row=%v error=%v", row, err)
	}
	if err := authorizeFeedbackNodeAction(ctx, service, ticket, "accept"); err != nil {
		t.Fatalf("admin node denied: %v", err)
	}
	ticket.SpaceID = "foreign-space"
	if _, err := readAuthorizedFeedback(ctx, service, "ticket"); !errors.Is(err, ErrFeedbackReadDenied) {
		t.Fatalf("missing space unexpectedly readable: %v", err)
	}
}

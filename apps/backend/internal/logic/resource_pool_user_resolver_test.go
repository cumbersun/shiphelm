package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"

	"github.com/google/uuid"
)

type resourcePoolUserLookupStub struct {
	byUserKey  map[string]*model.Users
	byUsername map[string]*model.Users
	calls      []string
}

func (s *resourcePoolUserLookupStub) FindByUserKeys(_ context.Context, keys []string) ([]*model.Users, error) {
	rows := make([]*model.Users, 0)
	seen := make(map[*model.Users]struct{})
	for _, key := range keys {
		s.calls = append(s.calls, "keys:"+key)
		for _, users := range []map[string]*model.Users{s.byUserKey, s.byUsername} {
			for _, user := range users {
				if user == nil || (!strings.EqualFold(strings.TrimSpace(user.UserKey), key) && !strings.EqualFold(strings.TrimSpace(user.Username), key)) {
					continue
				}
				if _, ok := seen[user]; ok {
					continue
				}
				seen[user] = struct{}{}
				rows = append(rows, user)
			}
		}
	}
	return rows, nil
}

func TestResolveResourcePoolLarkUserFallsBackToUsername(t *testing.T) {
	userID := uuid.New()
	lookup := &resourcePoolUserLookupStub{
		byUserKey: map[string]*model.Users{},
		byUsername: map[string]*model.Users{
			"Steve-Tools-FE-RDJ": {Id: userID.String(), UserKey: "Steve-RD-FE", Username: "Steve-Tools-FE-RDJ"},
		},
	}

	got, err := ResolveResourcePoolLarkUser(context.Background(), lookup, LarkSnapshotUser{UserID: "Steve-Tools-FE-RDJ"})
	if err != nil {
		t.Fatalf("ResolveResourcePoolLarkUser returned error: %v", err)
	}
	if got != userID {
		t.Fatalf("resolved user ID = %s, want %s", got, userID)
	}
	if len(lookup.calls) != 1 || lookup.calls[0] != "keys:Steve-Tools-FE-RDJ" {
		t.Fatalf("lookup calls = %v, want one case-insensitive lookup", lookup.calls)
	}
}

func TestResolveResourcePoolLarkUserMatchesUsernameIgnoringCase(t *testing.T) {
	userID := uuid.New()
	lookup := &resourcePoolUserLookupStub{
		byUserKey: map[string]*model.Users{},
		byUsername: map[string]*model.Users{
			"stored-row": {Id: userID.String(), UserKey: "rina-qc", Username: "Rina-QC"},
		},
	}

	got, err := ResolveResourcePoolLarkUser(context.Background(), lookup, LarkSnapshotUser{UserID: "RINA-QC"})
	if err != nil {
		t.Fatalf("ResolveResourcePoolLarkUser returned error: %v", err)
	}
	if got != userID {
		t.Fatalf("resolved user ID = %s, want %s", got, userID)
	}
}

func TestResolveResourcePoolLarkUserRejectsAmbiguousCaseInsensitiveUserKey(t *testing.T) {
	lookup := &resourcePoolUserLookupStub{
		byUserKey: map[string]*model.Users{
			"row-1": {Id: uuid.NewString(), UserKey: "Rina-QC"},
			"row-2": {Id: uuid.NewString(), UserKey: "rina-qc"},
		},
		byUsername: map[string]*model.Users{},
	}

	if _, err := ResolveResourcePoolLarkUser(context.Background(), lookup, LarkSnapshotUser{UserID: "RINA-QC"}); err == nil || !strings.Contains(err.Error(), "ambiguous case-insensitive user_key") {
		t.Fatalf("ResolveResourcePoolLarkUser error = %v, want ambiguous case-insensitive user_key error", err)
	}
}

func TestResolveResourcePoolLarkUserMatchesUserKeyIgnoringCase(t *testing.T) {
	userID := uuid.New()
	lookup := &resourcePoolUserLookupStub{
		byUserKey: map[string]*model.Users{
			"stored-row": {Id: userID.String(), UserKey: "Rina-QC"},
		},
		byUsername: map[string]*model.Users{},
	}

	got, err := ResolveResourcePoolLarkUser(context.Background(), lookup, LarkSnapshotUser{UserID: "rina-qc"})
	if err != nil {
		t.Fatalf("ResolveResourcePoolLarkUser returned error: %v", err)
	}
	if got != userID {
		t.Fatalf("resolved user ID = %s, want %s", got, userID)
	}
}

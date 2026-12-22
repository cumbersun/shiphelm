package logic

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type feedbackPoolFake struct {
	repo.ResourcePoolPeopleRepository
	query        repo.ResourcePoolPeopleQuery
	result       repo.ResourcePoolPeopleResult
	err          error
	defaultErr   error
	defaultCalls int
}

func (f *feedbackPoolFake) ListPeople(_ context.Context, q repo.ResourcePoolPeopleQuery) (repo.ResourcePoolPeopleResult, error) {
	f.query = q
	return f.result, f.err
}

func TestFeedbackResourcePoolInitialRolesAndWatchers(t *testing.T) {
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		t.Run(kind, func(t *testing.T) {
			actor, mainPerson, collaborator := uuid.NewString(), uuid.NewString(), uuid.NewString()
			otherRole := "PD"
			if role == "PD" {
				otherRole = "QC"
			}
			pool := &feedbackPoolFake{result: repo.ResourcePoolPeopleResult{List: []repo.ResourcePoolPerson{
				{UserID: mainPerson, Role: &role, Module: &repo.ResourcePoolModuleRef{ID: "module", BusinessID: "lead"}, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead"}, {ID: "collab"}}},
				{UserID: collaborator, Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: "collab"}}},
				{UserID: collaborator, Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: "collab"}}},
				{UserID: uuid.NewString(), Role: &otherRole, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead"}}},
				{UserID: uuid.NewString(), Role: nil, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead"}}},
				{UserID: uuid.NewString(), Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: "foreign"}}},
			}}}
			input := FeedbackCreateRequest{SpaceID: "space", FeedbackType: kind, BusinessID: "lead"}
			input.Attributes.BusinessModuleID = "module"
			input.Attributes.CollaborationBusinessIDs = []string{"collab", "collab", "lead"}
			people, err := feedbackInitialParticipants(context.Background(), pool, input, actor)
			if err != nil {
				t.Fatal(err)
			}
			if pool.query.SpaceID != "space" || pool.query.Role != "" || !reflect.DeepEqual(pool.query.BusinessIDs, []string{"lead", "collab"}) {
				t.Fatal(pool.query)
			}
			counts := map[string]int{}
			for _, person := range people {
				counts[person.RoleCode+":"+person.UserID]++
			}
			want := map[string]int{"TSCheck:00000000-0000-0000-0000-000000000099": 1, "TS:" + actor: 1, role + ":" + mainPerson: 1, "WATCHER:" + mainPerson: 1, "WATCHER:" + collaborator: 1}
			for _, person := range pool.result.List {
				if person.UserID != mainPerson && person.UserID != collaborator && len(person.Businesses) == 1 && person.Businesses[0].ID == "lead" && person.Role != nil && *person.Role == role {
					want["WATCHER:"+person.UserID] = 1
				}
			}
			if !reflect.DeepEqual(counts, want) {
				t.Fatalf("got %v want %v", counts, want)
			}
		})
	}
}

func TestFeedbackResourcePoolNoMatchesAndFailure(t *testing.T) {
	actor := uuid.NewString()
	input := FeedbackCreateRequest{FeedbackType: "suggestion", SpaceID: "space", BusinessID: "lead"}
	pool := &feedbackPoolFake{}
	got, err := feedbackInitialParticipants(context.Background(), pool, input, actor)
	if err != nil || !reflect.DeepEqual(got, []FeedbackParticipantInput{{RoleCode: "TS", UserID: actor}, {RoleCode: "TSCheck", UserID: "00000000-0000-0000-0000-000000000099"}}) {
		t.Fatal(got, err)
	}
	pool.err = errors.New("resource pool read failed")
	if _, err := feedbackInitialParticipants(context.Background(), pool, input, actor); !errors.Is(err, pool.err) {
		t.Fatal(err)
	}
	pool.err = nil
	input.Participants = []FeedbackParticipantInput{{RoleCode: "QC", UserID: uuid.NewString()}}
	if _, err := feedbackInitialParticipants(context.Background(), pool, input, actor); !errors.Is(err, ErrFeedbackActionRequest) {
		t.Fatal("opposite role accepted", err)
	}
}

type feedbackRoleFake struct {
	repo.FeedbackRepository
	row    *repo.FeedbackTicketRecord
	people []repo.FeedbackParticipantRecord
}

func (f *feedbackRoleFake) FindOne(context.Context, string) (*repo.FeedbackTicketRecord, error) {
	return f.row, nil
}
func (f *feedbackRoleFake) Participants(context.Context, string) ([]repo.FeedbackParticipantRecord, error) {
	return f.people, nil
}

func TestFeedbackAssignedHandlerCannotHandOffAndWatcherCannotWrite(t *testing.T) {
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		for _, assignedRole := range []string{role, "TS", "WATCHER", "PMO"} {
			row := &repo.FeedbackTicketRecord{ID: "id", SpaceID: "space", FeedbackType: kind, Stage: "pending_acceptance", CurrentStep: "acceptance", CreatedBy: "creator"}
			fake := &feedbackRoleFake{row: row, people: []repo.FeedbackParticipantRecord{{UserID: "user", RoleCode: assignedRole}}}
			service := &svc.ServiceContext{FeedbackRepo: fake}
			service.Config.FeedbackDemo.Enabled = true
			service.Config.FeedbackDemo.SpaceIDs = []string{"space"}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space"}})
			err := authorizeFeedbackNodeAction(ctx, service, row, "accept")
			if !errors.Is(err, ErrFeedbackActionDenied) {
				t.Fatalf("%s %s accept: %v", kind, assignedRole, err)
			}
			if assignedRole == "WATCHER" || assignedRole == "PMO" {
				if err := authorizeFeedbackWrite(ctx, service, row); !errors.Is(err, ErrFeedbackActionDenied) {
					t.Fatal("read-only participant can edit basics", assignedRole, err)
				}
				if err := validateFeedbackParticipants([]FeedbackParticipantInput{{RoleCode: "WATCHER", UserID: uuid.NewString()}}); err != nil {
					t.Fatal("watcher cannot be stored", err)
				}
			}
		}
	}
}

func TestFeedbackResourcePoolCreationNotificationTargetsCreator(t *testing.T) {
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		row := &repo.FeedbackTicketRecord{FeedbackType: kind, CurrentStep: "acceptance", CreatedBy: "creator"}
		event := feedbackNotificationForAction(row, "create", "creator", []repo.FeedbackParticipantRecord{{UserID: "creator", RoleCode: "TS"}, {UserID: "acceptor", RoleCode: role}, {UserID: "watcher", RoleCode: "WATCHER"}})
		if event == nil || !reflect.DeepEqual(event.RecipientIDs, []string{"creator"}) {
			t.Fatal(kind, event)
		}
	}
}

func TestFeedbackResourcePoolMapsAllStageRolesByBusinessAndModule(t *testing.T) {
	for kind, evaluationRole := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		t.Run(kind, func(t *testing.T) {
			actor := uuid.NewString()
			pool := &feedbackPoolFake{}
			want := map[string]int{"TSCheck:00000000-0000-0000-0000-000000000099": 1, "TS:" + actor: 1}
			addPerson := func(role, business, module string, stage, watcher bool) {
				id := uuid.NewString()
				person := repo.ResourcePoolPerson{UserID: id, Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: business}}}
				if module != "" {
					person.Module = &repo.ResourcePoolModuleRef{ID: module, BusinessID: business}
				}
				pool.result.List = append(pool.result.List, person)
				if role != "TS" && stage {
					want[role+":"+id] = 1
				}
				if watcher {
					want["WATCHER:"+id] = 1
				}
			}
			for _, role := range []string{evaluationRole, "TS"} {
				addPerson(role, "lead", "module", true, false)
				addPerson(role, "lead", "module", true, false)
				addPerson(role, "lead", "other-module", false, false)
				addPerson(role, "lead", "", false, false)
			}
			addPerson("PMO", "lead", "module", true, false)
			addPerson("PMO", "lead", "other-module", false, false)
			addPerson("PMO", "lead", "", false, false)
			for _, role := range []string{"PD", "QC", "TS", "TSCheck", "PMO", "FE", "OTHER"} {
				addPerson(role, "collab", "other-module", false, role == evaluationRole)
			}
			addPerson("OTHER", "lead", "module", false, false)
			addPerson(evaluationRole, "foreign", "module", false, false)
			input := FeedbackCreateRequest{SpaceID: "space", FeedbackType: kind, BusinessID: "lead"}
			input.Attributes.BusinessModuleID = "module"
			input.Attributes.CollaborationBusinessIDs = []string{"collab", "collab"}
			people, err := feedbackInitialParticipants(context.Background(), pool, input, actor)
			if err != nil {
				t.Fatal(err)
			}
			if pool.query.Role != "" || pool.query.SpaceID != "space" || !reflect.DeepEqual(pool.query.BusinessIDs, []string{"lead", "collab"}) {
				t.Fatalf("all business roles must be loaded once: %+v", pool.query)
			}
			got := map[string]int{}
			for _, person := range people {
				got[person.RoleCode+":"+person.UserID]++
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("stage/PMO/watcher creation snapshot mismatch: got=%v want=%v", got, want)
			}
		})
	}
}

func TestFeedbackParticipantsSupportsPMOAndRetainsCurrentHandler(t *testing.T) {
	actor := uuid.NewString()
	if err := validateFeedbackParticipants([]FeedbackParticipantInput{{RoleCode: "PMO", UserID: actor}}); err != nil {
		t.Fatalf("PMO must be stored independently: %v", err)
	}
	for _, step := range []string{"suggestion_evaluation", "ts_confirmation", "ts_review"} {
		t.Run(step, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			row := &repo.FeedbackTicketRecord{ID: uuid.NewString(), FeedbackType: "suggestion", CurrentStep: step}
			fake := &feedbackRoleFake{row: row, people: []repo.FeedbackParticipantRecord{{ID: uuid.NewString(), UserID: actor, RoleCode: feedbackNodeRole(row)}}}
			l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db, FeedbackRepo: fake}}
			if _, _, err := l.replaceFeedbackParticipants(row, nil); !errors.Is(err, ErrFeedbackActionRequest) {
				t.Fatalf("must reject clearing current handler before writes: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFeedbackPMOAndWatcherDoNotGrantNodeDuties(t *testing.T) {
	for _, test := range []struct {
		roles    []string
		readOnly bool
	}{
		{[]string{"PMO"}, true},
		{[]string{"PMO", "WATCHER"}, true},
		{[]string{"PMO", "TS"}, false},
		{[]string{"PMO", "QC", "WATCHER"}, false},
		{[]string{"PMO", "PD", "WATCHER"}, false},
		{[]string{"PMO", "TSCheck"}, false},
	} {
		people := []repo.FeedbackParticipantRecord{}
		for _, role := range test.roles {
			people = append(people, repo.FeedbackParticipantRecord{UserID: "actor", RoleCode: role})
		}
		people = append(people, repo.FeedbackParticipantRecord{UserID: "someone-else", RoleCode: "PD"})
		if got := feedbackWatcherOnly(people, "actor"); got != test.readOnly {
			t.Fatalf("readOnly(%v)=%v want %v", test.roles, got, test.readOnly)
		}
	}
}

func TestFeedbackResourcePoolCreatorAndCollaboratorDeduplication(t *testing.T) {
	actor, pmo := uuid.NewString(), uuid.NewString()
	ts, pmoRole := "TS", "PMO"
	pool := &feedbackPoolFake{result: repo.ResourcePoolPeopleResult{List: []repo.ResourcePoolPerson{
		{UserID: actor, Role: &ts, Module: &repo.ResourcePoolModuleRef{ID: "module", BusinessID: "lead"}, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead"}, {ID: "collab"}}},
		{UserID: pmo, Role: &pmoRole, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead", IsOwner: true}, {ID: "collab"}}},
	}}}
	input := FeedbackCreateRequest{FeedbackType: "issue", BusinessID: "lead"}
	input.Attributes.BusinessModuleID = "module"
	input.Attributes.CollaborationBusinessIDs = []string{"collab", "collab"}
	input.Participants = []FeedbackParticipantInput{{RoleCode: "TS", UserID: actor}, {RoleCode: "WATCHER", UserID: actor}}
	people, err := feedbackInitialParticipants(context.Background(), pool, input, actor)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, person := range people {
		got[person.RoleCode+":"+person.UserID]++
	}
	want := map[string]int{"TSCheck:00000000-0000-0000-0000-000000000099": 1, "TS:" + actor: 1, "WATCHER:" + actor: 1, "PMO:" + pmo: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
}

// The general TS roster no longer grants review duty; confirmation stays with the creator.
func TestFeedbackResourcePoolTSRosterDoesNotReceiveReviewDuty(t *testing.T) {
	for _, kind := range []string{"issue", "suggestion"} {
		t.Run(kind, func(t *testing.T) {
			id := uuid.NewString()
			role := "ts"
			person := repo.ResourcePoolPerson{UserID: id, Role: &role, Module: &repo.ResourcePoolModuleRef{ID: "module", BusinessID: "lead"}, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead"}}}
			pool := &feedbackPoolFake{result: repo.ResourcePoolPeopleResult{List: []repo.ResourcePoolPerson{person, person}}}
			input := FeedbackCreateRequest{FeedbackType: kind, SpaceID: "space", BusinessID: "lead"}
			input.Attributes.BusinessModuleID = "module"
			got, err := feedbackInitialParticipants(context.Background(), pool, input, uuid.NewString())
			if err != nil {
				t.Fatal(err)
			}
			counts := map[string]int{}
			for _, p := range got {
				if p.UserID == id {
					counts[p.RoleCode]++
				}
			}
			if !reflect.DeepEqual(counts, map[string]int{}) {
				t.Fatalf("space TS roster must not become reviewer: %v", counts)
			}
		})
	}
}

func TestFeedback8929DefaultsAndIndependentOwnerFallback(t *testing.T) {
	actor, pd, pmo, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString(), "00000000-0000-0000-0000-000000000099"
	pdRole, pmoRole, tsRole := "PD", "PMO", "TS"
	pool := &feedbackPoolFake{result: repo.ResourcePoolPeopleResult{List: []repo.ResourcePoolPerson{
		{UserID: pd, Role: &pdRole, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead", IsOwner: true}}},
		{UserID: pmo, Role: &pmoRole, Module: &repo.ResourcePoolModuleRef{ID: "module", BusinessID: "lead"}, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead"}}},
		{UserID: reviewer, Role: &tsRole},
	}}}
	request := FeedbackCreateRequest{FeedbackType: "suggestion", SpaceID: "space", BusinessID: "lead"}
	request.Attributes.BusinessModuleID = "module"
	got, err := feedbackInitialParticipants(context.Background(), pool, request, actor)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, p := range got {
		found[p.RoleCode+":"+p.UserID] = true
	}
	for _, key := range []string{"TS:" + actor, "PD:" + pd, "PMO:" + pmo, "TSCheck:" + reviewer} {
		if !found[key] {
			t.Errorf("missing %s in %v", key, got)
		}
	}
	if found["TS:"+reviewer] {
		t.Fatal("reviewer became confirmer")
	}
}

func TestFeedbackOwnerFallbackIsIndependentAndNeverUsesGeneralMembers(t *testing.T) {
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		for _, tc := range []struct {
			name                                       string
			moduleRole, modulePMO, ownerRole, ownerPMO bool
		}{
			{name: "both roles absent"},
			{name: "module acceptor and owner PMO", moduleRole: true, ownerRole: true, ownerPMO: true},
			{name: "owner acceptor and module PMO", modulePMO: true, ownerRole: true, ownerPMO: true},
			{name: "only acceptor owner", ownerRole: true},
			{name: "only PMO owner", ownerPMO: true},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				pool := &feedbackPoolFake{}
				want := map[string]bool{}
				for _, duty := range []string{role, "PMO"} {
					module, owner := tc.moduleRole, tc.ownerRole
					if duty == "PMO" {
						module, owner = tc.modulePMO, tc.ownerPMO
					}
					for _, source := range []string{"module", "owner", "other-module", "general-member"} {
						id := uuid.NewString()
						p := repo.ResourcePoolPerson{UserID: id, Role: &duty, Businesses: []repo.ResourcePoolBusinessRef{{ID: "lead", IsOwner: source == "owner"}}}
						if source == "module" || source == "other-module" {
							p.Module = &repo.ResourcePoolModuleRef{ID: source, BusinessID: "lead"}
						}
						if (source == "module" && !module) || (source == "owner" && !owner) {
							continue
						}
						pool.result.List = append(pool.result.List, p)
						if (source == "module" && module) || (source == "owner" && owner && !module) {
							want[duty+":"+id] = true
						}
					}
				}
				request := FeedbackCreateRequest{FeedbackType: kind, SpaceID: "space", BusinessID: "lead"}
				request.Attributes.BusinessModuleID = "module"
				people, err := feedbackInitialParticipants(context.Background(), pool, request, uuid.NewString())
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]bool{}
				for _, p := range people {
					if p.RoleCode == role || p.RoleCode == "PMO" {
						got[p.RoleCode+":"+p.UserID] = true
					}
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("module/Owner selection: got %v, want %v", got, want)
				}
			})
		}
	}
}

func (f *feedbackPoolFake) DefaultTSCheckUser(context.Context) (string, error) {
	f.defaultCalls++
	return "00000000-0000-0000-0000-000000000099", f.defaultErr
}

func TestFeedbackDefaultTSCheckIsKinaInsteadOfSpaceTSRoster(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		t.Run(kind, func(t *testing.T) {
			role := "TS"
			otherTS := uuid.NewString()
			pool := &feedbackPoolFake{result: repo.ResourcePoolPeopleResult{List: []repo.ResourcePoolPerson{{UserID: otherTS, Role: &role}}}}
			people, err := feedbackInitialParticipants(context.Background(), pool, FeedbackCreateRequest{FeedbackType: kind, SpaceID: "space", BusinessID: "lead"}, uuid.NewString())
			if err != nil {
				t.Fatal(err)
			}
			var reviewers []string
			for _, p := range people {
				if p.RoleCode == "TSCheck" {
					reviewers = append(reviewers, p.UserID)
				}
			}
			if !reflect.DeepEqual(reviewers, []string{"00000000-0000-0000-0000-000000000099"}) {
				t.Fatalf("TS Check must default only to Kina, got %v", reviewers)
			}
		})
	}
}

func TestFeedbackDefaultTSCheckLookupFailureAndExplicitOverride(t *testing.T) {
	input := FeedbackCreateRequest{FeedbackType: "issue", SpaceID: "space", BusinessID: "lead"}
	actor := uuid.NewString()
	for _, failure := range []error{repo.ErrFeedbackDefaultTSCheckUnavailable, errors.New("directory unavailable")} {
		pool := &feedbackPoolFake{defaultErr: failure}
		_, err := feedbackInitialParticipants(context.Background(), pool, input, actor)
		if err == nil {
			t.Fatal("missing default must not silently create empty TS Check")
		}
		if !errors.Is(failure, repo.ErrFeedbackDefaultTSCheckUnavailable) && !errors.Is(err, failure) {
			t.Fatal(err)
		}
	}
	explicit := uuid.NewString()
	input.Participants = []FeedbackParticipantInput{{RoleCode: "TSCheck", UserID: explicit}}
	pool := &feedbackPoolFake{defaultErr: errors.New("must not resolve unused default")}
	people, err := feedbackInitialParticipants(context.Background(), pool, input, actor)
	if err != nil || pool.defaultCalls != 0 {
		t.Fatal(people, err, pool.defaultCalls)
	}
	var found []string
	for _, p := range people {
		if p.RoleCode == "TSCheck" {
			found = append(found, p.UserID)
		}
	}
	if !reflect.DeepEqual(found, []string{explicit}) {
		t.Fatal(found)
	}
}

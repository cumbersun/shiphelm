package logic

import (
	"context"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

type securityAcceptanceTagMappingStub struct {
	businessIDsByTagID map[string][]string
}

func (s *securityAcceptanceTagMappingStub) GetBusinessIDsByTagIDs(_ context.Context, tagIDs []string) ([]string, error) {
	seen := map[string]struct{}{}
	result := make([]string, 0)
	for _, tagID := range tagIDs {
		for _, businessID := range s.businessIDsByTagID[tagID] {
			if _, exists := seen[businessID]; exists {
				continue
			}
			seen[businessID] = struct{}{}
			result = append(result, businessID)
		}
	}
	return result, nil
}

type securityAcceptanceBusinessLinkStub struct {
	businessIDs []string
}

func (s *securityAcceptanceBusinessLinkStub) ReplaceRequirementBusinesses(_ context.Context, _ string, businessIDs []string) error {
	s.businessIDs = append([]string(nil), businessIDs...)
	return nil
}

func (s *securityAcceptanceBusinessLinkStub) GetRequirementBusinessIDs(context.Context, string) ([]string, error) {
	return append([]string(nil), s.businessIDs...), nil
}

func (s *securityAcceptanceBusinessLinkStub) BatchGetRequirementBusinessIDs(context.Context, []string) (map[string][]string, error) {
	return map[string][]string{}, nil
}

func (*securityAcceptanceBusinessLinkStub) ReplaceProjectBusinesses(context.Context, string, []string) error {
	return nil
}

func (*securityAcceptanceBusinessLinkStub) GetProjectBusinessIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}

func (*securityAcceptanceBusinessLinkStub) BatchGetProjectBusinessIDs(context.Context, []string) (map[string][]string, error) {
	return map[string][]string{}, nil
}

func TestSecurityAcceptanceCompletionSyncsMappedCollaborationBusiness(t *testing.T) {
	t.Parallel()

	mapping := &securityAcceptanceTagMappingStub{businessIDsByTagID: map[string][]string{
		"security-tag": {"appsec-business"},
	}}
	links := &securityAcceptanceBusinessLinkStub{businessIDs: []string{"manual-business"}}
	service := &WorkItemService{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{
			TagBusinessMappingModel: mapping,
			BusinessLinkRepo:        links,
		},
	}

	service.syncSecurityAcceptanceBusinessLines("req-1", nil, []string{"security-tag"})
	if want := []string{"manual-business", "appsec-business"}; !reflect.DeepEqual(links.businessIDs, want) {
		t.Fatalf("business IDs after adding security tag = %v, want %v", links.businessIDs, want)
	}

	service.syncSecurityAcceptanceBusinessLines("req-1", []string{"security-tag"}, nil)
	if want := []string{"manual-business"}; !reflect.DeepEqual(links.businessIDs, want) {
		t.Fatalf("business IDs after removing security tag = %v, want %v", links.businessIDs, want)
	}
}

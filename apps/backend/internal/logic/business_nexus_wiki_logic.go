package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// EnsureBusinessNexusWiki 幂等地为一级或二级业务线创建 Nexus Wiki，并把业务线 ID
// 写入 knowledge_source_mappings.retrieval_policy.standalone_business_ids，作为 Codrive
// 本地的 UI/幂等缓存。Nexus 的权威 Domain -> Wiki 关系由随后发布的
// business.updated 事件投影到 wiki_context_bindings；业务线不能复用 project_id 绑定。
func (l *LifecycleAPILogic) EnsureBusinessNexusWiki(businessID string) (*types.LifecycleBusinessNexusEnsureResponse, error) {
	result, err := l.ensureBusinessNexusWiki(businessID)
	if err != nil {
		return nil, err
	}
	// 历史业务线的补建入口没有经过 CreateBusiness，因此需要主动发一条带 wikiId
	// 的业务线事件，让 Nexus 侧同步 Domain ↔ Wiki 绑定。
	l.publishBusinessNexusWikiEvent(result.BusinessID, result.WikiID)
	return result, nil
}

func (l *LifecycleAPILogic) ensureBusinessNexusWiki(businessID string) (*types.LifecycleBusinessNexusEnsureResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil, errors.New("server not configured")
	}
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return nil, errors.New("business id is required")
	}
	if l.svcCtx.NexusClient == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return nil, errors.New("nexus not configured")
	}

	business, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("business not found: %w", mapBusinessRepoLogicError(err))
	}

	if wikiID, wikiName, lookupErr := l.findBusinessNexusWiki(businessID); lookupErr != nil {
		return nil, lookupErr
	} else if wikiID != "" {
		return &types.LifecycleBusinessNexusEnsureResponse{
			BusinessID: businessID,
			WikiID:     wikiID,
			WikiName:   wikiName,
			Created:    false,
		}, nil
	}

	resp, err := createVerifiedNexusWiki(l.ctx, l.svcCtx.NexusClient, strings.TrimSpace(business.Name))
	if err != nil {
		return nil, err
	}
	wikiID := strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID))
	if wikiID == "" {
		return nil, errors.New("nexus wiki id is empty")
	}
	wikiName := firstNonEmpty(strings.TrimSpace(resp.DisplayName), strings.TrimSpace(resp.Name), strings.TrimSpace(business.Name))
	if err := l.svcCtx.KnowledgeMappingRepo.UpsertStandaloneWikiVisibility(l.ctx, wikiID, []string{businessID}); err != nil {
		return nil, fmt.Errorf("bind nexus wiki to business: %w", err)
	}

	// 与项目创建保持一致：若业务线成员身份仓已配置，则同步授予业务线成员写权限。
	if l.svcCtx.KnowledgeBaseIdentityRepo != nil {
		if err := l.grantProjectNexusWikiWriters(wikiID, []string{businessID}, nil); err != nil {
			return nil, fmt.Errorf("grant business wiki writers: %w", err)
		}
	}
	return &types.LifecycleBusinessNexusEnsureResponse{
		BusinessID: businessID,
		WikiID:     wikiID,
		WikiName:   wikiName,
		Created:    true,
	}, nil
}

// ensureBusinessNexusWikiOnCreate 兼容未配置 Nexus 的本地测试/旧部署；正式配置了
// Nexus 时，业务线创建与项目创建一样必须完成 Wiki 创建与绑定。
func (l *LifecycleAPILogic) ensureBusinessNexusWikiOnCreate(businessID, businessName string) (string, error) {
	if l == nil || l.svcCtx == nil {
		return "", nil
	}
	if l.svcCtx.NexusClient == nil && l.svcCtx.KnowledgeMappingRepo == nil {
		return "", nil
	}
	result, err := l.ensureBusinessNexusWiki(businessID)
	if err != nil {
		return "", err
	}
	if result == nil {
		return "", fmt.Errorf("business %s nexus wiki response is empty", strings.TrimSpace(businessName))
	}
	return result.WikiID, nil
}

func (l *LifecycleAPILogic) publishBusinessNexusWikiEvent(businessID, wikiID string) {
	if l == nil || l.svcCtx == nil || l.svcCtx.BusinessRepo == nil || strings.TrimSpace(wikiID) == "" {
		return
	}
	business, err := l.svcCtx.BusinessRepo.Get(l.ctx, strings.TrimSpace(businessID))
	if err != nil {
		return
	}
	snapshot := l.lifecycleBusinessFromRecord(business)
	snapshot.WikiID = strings.TrimSpace(wikiID)
	// Keep the provider lifecycle event aligned with normal business updates.
	// The binding is a fresh source fact even if the business row's UpdatedAt
	// still points at an older edit, so the publisher assigns a new version and
	// marks the Wiki association as source-authoritative.
	publishWebhookEventAsync("business", func() error {
		return publishBusinessWebhookEventWithOptions(l.ctx, l.svcCtx, snapshot, "business.updated", "source")
	})
}

func (l *LifecycleAPILogic) findBusinessNexusWiki(businessID string) (string, string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return "", "", nil
	}
	mappings, err := l.svcCtx.KnowledgeMappingRepo.ListEnabledMappings(l.ctx)
	if err != nil {
		// A mapping read failure must not be interpreted as "no Wiki": doing
		// so creates another remote Wiki and loses idempotence.
		return "", "", fmt.Errorf("list business nexus mappings: %w", err)
	}
	businessID = strings.TrimSpace(businessID)
	for _, mapping := range mappings {
		if mapping.ProjectID != "" || mapping.SkillID != "" || !mapping.Enabled || strings.TrimSpace(mapping.WikiID) == "" {
			continue
		}
		for _, candidate := range standaloneBusinessIDs(mapping.RetrievalPolicy) {
			if candidate == businessID {
				return strings.TrimSpace(mapping.WikiID), strings.TrimSpace(mapping.WikiName), nil
			}
		}
	}
	return "", "", nil
}

func (l *LifecycleAPILogic) businessNexusWikiIDs() map[string]string {
	result := map[string]string{}
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return result
	}
	mappings, err := l.svcCtx.KnowledgeMappingRepo.ListEnabledMappings(l.ctx)
	if err != nil {
		return result
	}
	for _, mapping := range mappings {
		if mapping.ProjectID != "" || mapping.SkillID != "" || !mapping.Enabled || strings.TrimSpace(mapping.WikiID) == "" {
			continue
		}
		for _, businessID := range standaloneBusinessIDs(mapping.RetrievalPolicy) {
			if businessID != "" {
				result[businessID] = strings.TrimSpace(mapping.WikiID)
			}
		}
	}
	return result
}

func standaloneBusinessIDs(policy map[string]any) []string {
	raw, err := json.Marshal(policy)
	if err != nil {
		return nil
	}
	return extractStandaloneBusinessIDs(raw)
}

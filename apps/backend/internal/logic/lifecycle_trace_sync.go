package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type lifecycleTraceLink struct {
	TraceID         string
	TraceDocPath    string
	TraceDocsBranch string
	TraceStatus     string
	TraceStatusText string
}

func lifecycleTraceFromCardState(state types.LifecycleCardState) lifecycleTraceLink {
	return normalizeLifecycleTraceLink(lifecycleTraceLink{
		TraceID:         state.TraceID,
		TraceDocPath:    state.TraceDocPath,
		TraceDocsBranch: state.TraceDocsBranch,
		TraceStatus:     state.TraceStatus,
		TraceStatusText: state.TraceStatusText,
	})
}

func lifecycleTraceFromTask(task types.Task) lifecycleTraceLink {
	return normalizeLifecycleTraceLink(lifecycleTraceLink{
		TraceID:         task.TraceID,
		TraceDocPath:    task.TraceDocPath,
		TraceDocsBranch: task.TraceDocsBranch,
		TraceStatus:     task.TraceStatus,
		TraceStatusText: task.TraceStatusText,
	})
}

func lifecycleTraceFromLifecycleTask(task types.LifecycleTask) lifecycleTraceLink {
	return normalizeLifecycleTraceLink(lifecycleTraceLink{
		TraceID:         task.TraceID,
		TraceDocPath:    task.TraceDocPath,
		TraceDocsBranch: task.TraceDocsBranch,
		TraceStatus:     task.TraceStatus,
		TraceStatusText: task.TraceStatusText,
	})
}

func lifecycleTraceFromRequirementExtra(extra lifecycleRequirementExtra) lifecycleTraceLink {
	return normalizeLifecycleTraceLink(lifecycleTraceLink{
		TraceID:         extra.TraceID,
		TraceDocPath:    extra.TraceDocPath,
		TraceDocsBranch: extra.TraceDocsBranch,
		TraceStatus:     extra.TraceStatus,
		TraceStatusText: extra.TraceStatusText,
	})
}

func lifecycleTraceFromMap(payload map[string]any) lifecycleTraceLink {
	if payload == nil {
		return lifecycleTraceLink{}
	}
	return normalizeLifecycleTraceLink(lifecycleTraceLink{
		TraceID:         firstNonEmpty(lifecycleStringValue(payload["traceId"]), lifecycleStringValue(payload["trace_id"])),
		TraceDocPath:    firstNonEmpty(lifecycleStringValue(payload["traceDocPath"]), lifecycleStringValue(payload["trace_doc_path"])),
		TraceDocsBranch: firstNonEmpty(lifecycleStringValue(payload["traceDocsBranch"]), lifecycleStringValue(payload["docsBranch"]), lifecycleStringValue(payload["trace_docs_branch"]), lifecycleStringValue(payload["docs_branch"])),
		TraceStatus:     firstNonEmpty(lifecycleStringValue(payload["traceStatus"]), lifecycleStringValue(payload["trace_status"])),
		TraceStatusText: firstNonEmpty(lifecycleStringValue(payload["traceStatusText"]), lifecycleStringValue(payload["trace_status_text"]), lifecycleStringValue(payload["traceError"]), lifecycleStringValue(payload["trace_error"])),
	})
}

func lifecycleStringValue(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}
	return ""
}

func lifecycleTraceForCard(extra lifecycleRequirementExtra, cardID string) lifecycleTraceLink {
	requirementTrace := lifecycleTraceFromRequirementExtra(extra)
	if requirementTrace.TraceID != "" {
		return requirementTrace
	}
	return lifecycleTraceFromCardState(extra.Cards[strings.TrimSpace(cardID)])
}

func (l *LifecycleAPILogic) lifecycleTraceForTaskCreation(requirementID string, extra lifecycleRequirementExtra, cardID string) (lifecycleTraceLink, error) {
	link := lifecycleTraceForCard(extra, cardID)
	if link.TraceID != "" {
		return link, nil
	}
	return l.lifecycleTraceFromRequirementTasks(requirementID)
}

func (l *LifecycleAPILogic) lifecycleTraceFromRequirementTasks(requirementID string) (lifecycleTraceLink, error) {
	requirementID = strings.TrimSpace(requirementID)
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTasksModel == nil || requirementID == "" {
		return lifecycleTraceLink{}, nil
	}
	count, err := l.svcCtx.RequirementTasksModel.Count(l.ctx, model.RequirementTasksFilter{RequirementID: requirementID})
	if err != nil {
		return lifecycleTraceLink{}, err
	}
	if count == 0 {
		return lifecycleTraceLink{}, nil
	}
	rows, err := l.svcCtx.RequirementTasksModel.FindList(l.ctx, model.RequirementTasksFilter{RequirementID: requirementID}, 0, int(count))
	if err != nil {
		return lifecycleTraceLink{}, err
	}
	for _, row := range rows {
		task, err := taskToLifecycle(row)
		if err != nil {
			continue
		}
		link := lifecycleTraceFromLifecycleTask(task)
		if link.TraceID != "" {
			return link, nil
		}
	}
	return lifecycleTraceLink{}, nil
}

func normalizeLifecycleTraceLink(link lifecycleTraceLink) lifecycleTraceLink {
	link.TraceID = strings.TrimSpace(link.TraceID)
	link.TraceDocPath = normalizeLifecycleTraceDocPath(link.TraceID, link.TraceDocPath)
	link.TraceDocsBranch = strings.TrimSpace(link.TraceDocsBranch)
	link.TraceStatus = strings.TrimSpace(link.TraceStatus)
	link.TraceStatusText = strings.TrimSpace(link.TraceStatusText)
	if link.TraceID != "" && link.TraceStatus == "" {
		link.TraceStatus = "linked"
	}
	if link.TraceStatus != "" && link.TraceStatusText == "" {
		link.TraceStatusText = lifecycleTraceStatusText(link.TraceStatus)
	}
	return link
}

func normalizeLifecycleTraceDocPath(traceID, docPath string) string {
	traceID = strings.TrimSpace(traceID)
	docPath = strings.TrimSpace(docPath)
	if traceID == "" {
		return docPath
	}
	if docPath == "" {
		return fmt.Sprintf("traces/%s", traceID)
	}

	docPath = strings.ReplaceAll(docPath, "\\", "/")
	for strings.HasPrefix(docPath, "./") {
		docPath = strings.TrimPrefix(docPath, "./")
	}
	docPath = strings.TrimSuffix(docPath, "/")
	for _, prefix := range []string{".ray/docs/", "docs/"} {
		if strings.HasPrefix(docPath, prefix) {
			docPath = strings.TrimPrefix(docPath, prefix)
			break
		}
	}

	traceDir := fmt.Sprintf("traces/%s", traceID)
	switch docPath {
	case fmt.Sprintf("%s/trace.md", traceDir), fmt.Sprintf("traces/%s.md", traceID):
		return traceDir
	}
	if strings.HasSuffix(docPath, "/trace.md") {
		return strings.TrimSuffix(docPath, "/trace.md")
	}
	return docPath
}

func mergeLifecycleTraceLink(base, override lifecycleTraceLink) lifecycleTraceLink {
	if override.TraceID != "" {
		base.TraceID = override.TraceID
	}
	if override.TraceDocPath != "" {
		base.TraceDocPath = override.TraceDocPath
	}
	if override.TraceDocsBranch != "" {
		base.TraceDocsBranch = override.TraceDocsBranch
	}
	if override.TraceStatus != "" {
		base.TraceStatus = override.TraceStatus
	}
	if override.TraceStatusText != "" {
		base.TraceStatusText = override.TraceStatusText
	}
	return normalizeLifecycleTraceLink(base)
}

func lifecycleTraceStatusText(status string) string {
	switch strings.TrimSpace(status) {
	case "linked":
		return "trace 文档已关联"
	case "missing":
		return "trace 文档缺失"
	case "sync_failed":
		return "trace 同步失败"
	default:
		return ""
	}
}

func applyLifecycleTraceToCard(state types.LifecycleCardState, link lifecycleTraceLink) types.LifecycleCardState {
	link = normalizeLifecycleTraceLink(link)
	if link.TraceID != "" {
		state.TraceID = link.TraceID
	}
	if link.TraceDocPath != "" {
		state.TraceDocPath = link.TraceDocPath
	}
	if link.TraceDocsBranch != "" {
		state.TraceDocsBranch = link.TraceDocsBranch
	}
	if link.TraceStatus != "" {
		state.TraceStatus = link.TraceStatus
	}
	if link.TraceStatusText != "" {
		state.TraceStatusText = link.TraceStatusText
	}
	return state
}

func applyLifecycleTraceToExtra(extra lifecycleRequirementExtra, cardID string, link lifecycleTraceLink) lifecycleRequirementExtra {
	link = normalizeLifecycleTraceLink(link)
	if link.TraceID == "" && link.TraceStatus == "" {
		return extra
	}
	if link.TraceID != "" {
		extra.TraceID = link.TraceID
	}
	if link.TraceDocPath != "" {
		extra.TraceDocPath = link.TraceDocPath
	}
	if link.TraceDocsBranch != "" {
		extra.TraceDocsBranch = link.TraceDocsBranch
	}
	if link.TraceStatus != "" {
		extra.TraceStatus = link.TraceStatus
	}
	if link.TraceStatusText != "" {
		extra.TraceStatusText = link.TraceStatusText
	}
	if strings.TrimSpace(cardID) != "" {
		if extra.Cards == nil {
			extra.Cards = map[string]types.LifecycleCardState{}
		}
		state := extra.Cards[cardID]
		extra.Cards[cardID] = applyLifecycleTraceToCard(state, link)
	}
	return extra
}

func ensureLifecycleTraceCompatible(existing, incoming lifecycleTraceLink) error {
	existing = normalizeLifecycleTraceLink(existing)
	incoming = normalizeLifecycleTraceLink(incoming)
	if existing.TraceID == "" || incoming.TraceID == "" || existing.TraceID == incoming.TraceID {
		return nil
	}
	return fmt.Errorf("traceId 已绑定为 %s，不能切换为 %s", existing.TraceID, incoming.TraceID)
}

func validateTaskTraceSubmission(ctx context.Context, svcCtx *svc.ServiceContext, taskID string, metadata map[string]any) error {
	incoming := lifecycleTraceFromMap(metadata)
	if incoming.TraceID == "" {
		return nil
	}
	if svcCtx == nil || svcCtx.RequirementTasksModel == nil || svcCtx.RequirementsModel == nil {
		return ensureLifecycleTraceRemoteReady(incoming)
	}
	taskRow, err := svcCtx.RequirementTasksModel.FindOne(ctx, strings.TrimSpace(taskID))
	if err != nil {
		if err == model.ErrNotFound {
			return ensureLifecycleTraceRemoteReady(incoming)
		}
		return err
	}
	requirementID := strings.TrimSpace(taskRow.RequirementId.String)
	if requirementID == "" {
		return ensureLifecycleTraceRemoteReady(incoming)
	}
	row, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		if err == model.ErrNotFound {
			return ensureLifecycleTraceRemoteReady(incoming)
		}
		return err
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return err
	}
	existing := lifecycleTraceFromRequirementExtra(normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row)))
	if err := ensureLifecycleTraceCompatible(existing, incoming); err != nil {
		return err
	}
	return ensureLifecycleTraceRemoteReady(mergeLifecycleTraceLink(existing, incoming))
}

func syncTaskTraceToLifecycle(ctx context.Context, svcCtx *svc.ServiceContext, task types.Task) error {
	if svcCtx == nil || svcCtx.RequirementsModel == nil {
		return nil
	}
	link := lifecycleTraceFromTask(task)
	if link.TraceID == "" && link.TraceStatus == "" {
		return nil
	}
	requirementID := strings.TrimSpace(task.RequirementID)
	cardID := strings.TrimSpace(task.CardID)
	if requirementID == "" {
		return nil
	}
	row, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		return err
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	if err := ensureLifecycleTraceCompatible(lifecycleTraceFromRequirementExtra(extra), link); err != nil {
		return err
	}
	extra = applyLifecycleTraceToExtra(extra, cardID, link)
	root, err := parseExtraBucket(row.Extra, &lifecycleRequirementExtra{})
	if err != nil {
		return err
	}
	text, err := writeExtraBucket(root, normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row)))
	if err != nil {
		return err
	}
	row.Extra = text
	row.UpdatedAt = time.Now()
	return svcCtx.RequirementsModel.Update(ctx, row)
}

func ensureLifecycleTraceRemoteReady(link lifecycleTraceLink) error {
	link = normalizeLifecycleTraceLink(link)
	if link.TraceID == "" {
		return nil
	}
	if link.TraceStatus == "missing" {
		return nil
	}
	if !lifecycleTraceReady(link) {
		return nil
	}
	if link.TraceDocsBranch == "" {
		return fmt.Errorf("traceDocsBranch is required when traceStatus is linked; push the docs repository branch before reporting linked")
	}
	return nil
}

func lifecycleTraceReady(link lifecycleTraceLink) bool {
	link = normalizeLifecycleTraceLink(link)
	switch link.TraceStatus {
	case "", "linked":
		return link.TraceID != ""
	case "missing":
		return true
	default:
		return false
	}
}

func lifecycleTraceBlockReason(link lifecycleTraceLink) string {
	link = normalizeLifecycleTraceLink(link)
	if lifecycleTraceReady(link) {
		return ""
	}
	if link.TraceStatusText != "" {
		return link.TraceStatusText
	}
	if link.TraceID == "" {
		return "traceId 未同步，无法进入下一阶段"
	}
	return "trace 文档状态不可用，无法进入下一阶段"
}

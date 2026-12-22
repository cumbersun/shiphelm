package logic

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/types"
)

var ErrMulticaBugNotExecutable = errors.New("bug is not executable")

func (s *MulticaService) BugBinding(ctx context.Context, userID, bugID string) (*MulticaBinding, error) {
	if err := NewLifecycleAPILogic(ctx, s.ctx).EnsureBugReadable(bugID); err != nil {
		return nil, err
	}
	return s.findTargetBinding(ctx, multicaBindingTarget{BugID: bugID})
}

func (s *MulticaService) CreateBugIssue(ctx context.Context, userID, bugID string, req MulticaCreateIssueRequest) (*MulticaBinding, error) {
	if !s.cfg.IssueCreateEnabled {
		return nil, ErrMulticaDisabled
	}
	if err := NewLifecycleAPILogic(ctx, s.ctx).EnsureBugReadable(bugID); err != nil {
		return nil, err
	}
	bug, err := s.ctx.BugsModel.FindOne(ctx, bugID)
	if err != nil {
		return nil, err
	}
	ids, err := s.ctx.BugWorkItemsModel.FindWorkItemIDsByAssignee(ctx, bugID, userID)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrAgentBugPermissionDenied
	}
	switch bug.Status {
	case types.BugStatusNew, types.BugStatusHandling, types.BugStatusReopened:
	default:
		return nil, ErrMulticaBugNotExecutable
	}
	return s.createIssueForTarget(ctx, userID, multicaBindingTarget{BugID: bugID}, req, func() (multica.IssueRequest, error) {
		space, err := resolveCanonicalBugSpaceForBug(ctx, s.ctx, bug)
		if err != nil {
			return multica.IssueRequest{}, err
		}
		path := "/project-space/bugs/" + url.PathEscape(bugID)
		if space != "" {
			path += "?spaceId=" + url.QueryEscape(space)
		}
		return multica.IssueRequest{Title: "[Codrive] " + bug.BugNo + " " + bug.Title, Description: fmt.Sprintf("# Codrive Bug\n\n- 编号：%s\n- 标题：%s\n- Bug 详情：%s\n\n## Bug 描述\n\n%s", bug.BugNo, multicaTemplateInline(bug.Title), multicaAbsoluteCodriveAddress(s.cfg.CodriveBaseURL, path), bug.Description)}, nil
	})
}

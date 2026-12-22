package logic

import (
	"context"
	"net/url"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
)

func abeeDailyObjectLinkConfig(cfg config.Config) config.Config {
	// The daily card is sent by LarkAbee, whose site origin can differ from
	// notification webhooks in the same deployment.
	cfg.LarkNotify.BoardBaseURL = cfg.LarkAbee.BoardBaseURL
	return cfg
}

// The verifier supplies only an object ID. Resolve route parameters from
// Backend records after verification; never ask the summary model to invent a URL.
func abeeDailyObjectURLResolver(svcCtx *svc.ServiceContext) func(context.Context, AbeeDailyVerification) string {
	return func(ctx context.Context, row AbeeDailyVerification) string {
		if svcCtx == nil || row.Status != "verified" || strings.TrimSpace(row.ObjectID) == "" {
			return ""
		}
		linkCfg := abeeDailyObjectLinkConfig(svcCtx.Config)
		cfg := &linkCfg
		switch row.ObjectType {
		case "requirement":
			if svcCtx.RequirementsModel == nil {
				return ""
			}
			spaceID, err := svcCtx.RequirementsModel.GetSpaceIDByRequirementID(ctx, row.ObjectID)
			if err != nil || spaceID == "" {
				return ""
			}
			return larknotify.ActivityObjectURL(cfg, larknotify.ActivityObjectLink{ObjectType: "requirement", ObjectID: row.ObjectID, SpaceID: spaceID})
		case "bug":
			if svcCtx.BugsModel == nil {
				return ""
			}
			bug, err := svcCtx.BugsModel.FindOne(ctx, row.ObjectID)
			if err != nil || bug == nil || !bug.SpaceId.Valid || bug.SpaceId.String == "" {
				return ""
			}
			return larknotify.ActivityObjectURL(cfg, larknotify.ActivityObjectLink{ObjectType: "bug", ObjectID: row.ObjectID, SpaceID: bug.SpaceId.String})
		case "work_item":
			if svcCtx.WorkItemsModel == nil || svcCtx.RequirementsModel == nil {
				return ""
			}
			item, err := svcCtx.WorkItemsModel.FindOne(ctx, row.ObjectID)
			if err != nil || item == nil || item.RequirementId == "" {
				return ""
			}
			spaceID, err := svcCtx.RequirementsModel.GetSpaceIDByRequirementID(ctx, item.RequirementId)
			if err != nil || spaceID == "" {
				return ""
			}
			return larknotify.ActivityObjectURL(cfg, larknotify.ActivityObjectLink{ObjectType: "task", ObjectID: row.ObjectID, SpaceID: spaceID, RequirementID: item.RequirementId})
		case "project":
			if svcCtx.ProjectRepo == nil {
				return ""
			}
			project, err := svcCtx.ProjectRepo.Get(ctx, row.ObjectID)
			if err != nil || project.ID == "" || project.SpaceID == "" {
				return ""
			}
			base := strings.TrimSuffix(strings.TrimSpace(cfg.LarkNotify.BoardBaseURL), "/")
			if base == "" {
				return ""
			}
			return base + "/project-space/projects/" + url.PathEscape(project.ID) + "?spaceId=" + url.QueryEscape(project.SpaceID)
		}
		return ""
	}
}

func abeeDailyTrustedObjectURL(raw, configuredBase string) bool {
	u, err := url.Parse(raw)
	base, baseErr := url.Parse(strings.TrimSpace(configuredBase))
	if err != nil || baseErr != nil || u.Scheme != "https" || base.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Host != base.Host || !strings.HasPrefix(u.Path, strings.TrimSuffix(base.Path, "/")+"/project-space/") {
		return false
	}
	return strings.HasPrefix(u.Path, "/project-space/requirements-v2") ||
		strings.HasPrefix(u.Path, "/project-space/requirements/") ||
		strings.HasPrefix(u.Path, "/project-space/bugs/") ||
		strings.HasPrefix(u.Path, "/project-space/projects/")
}

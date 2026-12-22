package handler

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type cosignalTargetQuery struct{ Text, RequirementID, WorkItemID string }

func parseCosignalTargetQuery(raw, issuer string) (cosignalTargetQuery, error) {
	var out cosignalTargetQuery
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		if len(raw) > 200 {
			return out, fmt.Errorf("搜索关键词过长")
		}
		out.Text = raw
		return out, nil
	}
	u, err := url.Parse(raw)
	base, baseErr := url.Parse(issuer)
	if err != nil || baseErr != nil || u.User != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) || u.Host == "" {
		return out, fmt.Errorf("请粘贴当前 Codrive 站点的需求或工作项链接")
	}
	// cardId is a requirement-page card, not a Workflow node key. Only object IDs constrain targets.
	path := strings.TrimSuffix(u.Path, "/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/project-space/requirements-v2":
		out.RequirementID = u.Query().Get("requirementId")
		out.WorkItemID = u.Query().Get("workItemId")
	case len(parts) == 3 && parts[0] == "project-space" && parts[1] == "requirements":
		out.RequirementID = parts[2]
	case len(parts) == 5 && parts[0] == "project-space" && parts[1] == "requirements" && parts[3] == "work-items":
		out.RequirementID = parts[2]
		out.WorkItemID = parts[4]
	default:
		return out, fmt.Errorf("暂不支持此链接，请复制 Codrive 需求或工作项详情页链接")
	}
	id := regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
	if !id.MatchString(out.RequirementID) || (out.WorkItemID != "" && !id.MatchString(out.WorkItemID)) {
		return out, fmt.Errorf("链接中缺少有效的需求或工作项标识")
	}
	for key, value := range map[string]string{"requirementId": out.RequirementID, "workItemId": out.WorkItemID} {
		if values, ok := u.Query()[key]; ok && (len(values) != 1 || values[0] != value) {
			return out, fmt.Errorf("链接中的目标信息不一致，请重新复制详情页链接")
		}
	}
	return out, nil
}

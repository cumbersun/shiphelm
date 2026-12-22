package handler

import (
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"net/url"
	"strings"
)

// Workflow rows come first. Preserve original IDs for existing selected requests;
// only the discovery list is deduplicated, never persisted records or permissions.
func mergeWorkflowMaterials(workflow, platform []lc.Material, selected string) []lc.Material {
	rows := append(append([]lc.Material{}, workflow...), platform...)
	if selected != "" {
		return rows
	}
	parent := make([]int, len(rows))
	for i := range parent {
		parent[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		if parent[i] != i {
			parent[i] = root(parent[i])
		}
		return parent[i]
	}
	seen := map[string]int{}
	for i, row := range rows {
		keys := append([]string{}, row.OriginIDs...)
		if row.ID != "" {
			keys = append(keys, "selection:"+row.ID)
		}
		if strings.EqualFold(row.Kind, "LINK") {
			if key := larkMaterialIdentity(row.SourceURL); key != "" {
				keys = append(keys, "link:"+key)
			}
		}
		for _, key := range keys {
			if key == "" {
				continue
			}
			if previous, ok := seen[key]; ok {
				a, b := root(i), root(previous)
				if a < b {
					parent[b] = a
				} else {
					parent[a] = b
				}
			} else {
				seen[key] = i
			}
		}
	}
	result := make([]lc.Material, 0, len(rows))
	for i, row := range rows {
		if root(i) == i {
			result = append(result, row)
		}
	}
	return result
}

// Keep tenant, document type/token and query semantics. Only normalize host,
// query ordering, trailing slash and anchors; never infer identity from a title.
func larkMaterialIdentity(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "feishu.cn" && !strings.HasSuffix(host, ".feishu.cn") && host != "larksuite.com" && !strings.HasSuffix(host, ".larksuite.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || parts[1] == "" {
		return ""
	}
	switch parts[0] {
	case "docx", "docs", "wiki", "sheets", "base", "slides":
	default:
		return ""
	}
	u.Host, u.Fragment, u.RawFragment = host, "", ""
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), ""
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ""
	}
	u.RawQuery = query.Encode()
	return u.String()
}

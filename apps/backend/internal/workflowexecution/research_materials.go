// External research materials store references only.
// @owner Codrive
package workflowexecution

import (
	"net/url"
	"regexp"
	"strings"
)

type ResearchMaterial struct {
	URL              string `json:"url,omitempty"`
	OutputID         string `json:"outputId"`
	SourceMaterialID string `json:"sourceMaterialId"`
	Title            string `json:"title"`
	Mime             string `json:"mime"`
	Size             int64  `json:"size"`
	SHA256           string `json:"sha256"`
	GatewayID        string `json:"gatewayId"`
	WorkspaceRef     string `json:"workspaceRef"`
	RelativePath     string `json:"relativePath"`
}

var researchDigestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validateResearchMaterial(m ResearchMaterial) error {
	if m.URL != "" {
		u, err := url.Parse(m.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "Lark 链接无效")
		}
		host := u.Hostname()
		valid := host == "larksuite.com" || host == "feishu.cn" || strings.HasSuffix(host, ".larksuite.com") || strings.HasSuffix(host, ".feishu.cn")
		if !valid || !regexp.MustCompile(`^/(docx|docs|wiki)/[^/]+`).MatchString(u.Path) || m.OutputID != "report" || m.SourceMaterialID == "" || len(m.SourceMaterialID) > 128 || strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 200 || m.RelativePath != "" || m.GatewayID != "" || m.WorkspaceRef != "" || m.SHA256 != "" || m.Size != 0 || m.Mime != "" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "Lark 材料引用无效")
		}
		return nil
	}

	if m.SourceMaterialID == "" || len(m.SourceMaterialID) > 128 || strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 200 || m.Size < 1 || m.Size > 100*1024*1024 || !researchDigestPattern.MatchString(m.SHA256) || !validID(m.GatewayID) || !strings.HasPrefix(m.WorkspaceRef, "wsref_") || !validID(strings.TrimPrefix(m.WorkspaceRef, "wsref_")) || !validDocumentPath(m.RelativePath) {
		return fail(422, "INVALID_RESEARCH_MATERIAL", "材料来源、大小、哈希或授权目录引用无效")
	}
	for _, part := range strings.Split(m.RelativePath, "/") {
		if strings.HasPrefix(part, ".") {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "不能登记隐藏文件")
		}
	}
	if m.OutputID == "report" {
		if m.Mime != "text/html" && m.Mime != "text/markdown" && m.Mime != "text/plain" && m.Mime != "application/pdf" && m.Mime != "application/zip" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "报告格式无效")
		}
	} else if m.OutputID == "evidence-images" {
		if m.Mime != "image/png" && m.Mime != "image/jpeg" && m.Mime != "image/webp" && m.Mime != "application/zip" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "证据必须为图片或 ZIP 压缩包")
		}
	} else {
		return fail(422, "INVALID_RESEARCH_MATERIAL", "未知产物项")
	}
	return nil
}

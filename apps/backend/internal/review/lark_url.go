package review

import (
	"net/url"
	"strings"
)

// LarkObject describes a parsed Feishu/Lark cloud document URL.
type LarkObject struct {
	URL             string
	Host            string
	ObjType         string // docx | wiki | sheet | bitable | minutes
	Token           string
	ExplicitPrdMark bool
}

// ParseLarkURL recognizes common Feishu/Lark cloud-doc URL shapes.
// Wiki tokens are returned as ObjType=wiki; callers resolve via get_node.
func ParseLarkURL(raw string) (*LarkObject, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, false
	}
	host := strings.ToLower(parsed.Host)
	if !isLarkHost(host) {
		return nil, false
	}
	path := strings.Trim(parsed.Path, "/")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return nil, false
	}
	kind, token := strings.ToLower(parts[0]), parts[1]
	objType := ""
	switch kind {
	case "docx":
		objType = QualityLarkObjDocx
	case "wiki":
		objType = QualityLarkObjWiki
	case "sheets", "sheet":
		objType = QualityLarkObjSheet
	case "base":
		objType = QualityLarkObjBitable
	case "minutes":
		objType = QualityLarkObjMinutes
	case "docs":
		// Legacy docs links are accepted but treated as unresolved until converted.
		objType = "docs"
	default:
		return nil, false
	}
	if strings.TrimSpace(token) == "" {
		return nil, false
	}
	explicit := HasExplicitPrdMarker(raw, parsed.Query().Get("codrive_role"))
	return &LarkObject{
		URL:             parsed.String(),
		Host:            host,
		ObjType:         objType,
		Token:           token,
		ExplicitPrdMark: explicit,
	}, true
}

func isLarkHost(host string) bool {
	return strings.HasSuffix(host, ".larksuite.com") ||
		strings.HasSuffix(host, ".feishu.cn") ||
		host == "larksuite.com" ||
		host == "feishu.cn"
}

// HasExplicitPrdMarker reports whether title/URL text or codrive_role marks a PRD.
func HasExplicitPrdMarker(raw, roleQuery string) bool {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "[prd]") || strings.Contains(lower, "【prd】") || strings.Contains(lower, "#prd") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(roleQuery), "prd")
}

// IsLarkQualityFormat reports whether an artifact format is a Lark cloud object.
func IsLarkQualityFormat(format string) bool {
	format = strings.ToLower(strings.TrimSpace(format))
	return strings.HasPrefix(format, "lark_")
}

// LarkObjTypeFromFormat maps lark_docx → docx.
func LarkObjTypeFromFormat(format string) string {
	format = strings.ToLower(strings.TrimSpace(format))
	if !strings.HasPrefix(format, "lark_") {
		return ""
	}
	return strings.TrimPrefix(format, "lark_")
}

// QualityFormatForLarkObjType maps docx → lark_docx, wiki → lark_wiki.
// Legacy docs links remain unresolved until converted.
func QualityFormatForLarkObjType(objType string) string {
	objType = strings.ToLower(strings.TrimSpace(objType))
	if objType == "" || objType == "docs" {
		return ""
	}
	return "lark_" + objType
}

// BuildLarkLocateURL appends a docx block/record hash fragment when possible.
func BuildLarkLocateURL(sourceURL, blockID string) string {
	sourceURL = strings.TrimSpace(sourceURL)
	blockID = strings.TrimSpace(blockID)
	if sourceURL == "" {
		return ""
	}
	if blockID == "" {
		return sourceURL
	}
	if i := strings.Index(sourceURL, "#"); i >= 0 {
		sourceURL = sourceURL[:i]
	}
	return sourceURL + "#" + blockID
}

package types

import (
	"encoding/json"
	"strings"
)

// FlexibleStringSlice 兼容 JSON 中字符串和数组两种格式，用于前后端过渡期兼容。
// 旧前端发 "be"（string），新前端发 ["be"]（array），后端均能接受。
type FlexibleStringSlice []string

func (f *FlexibleStringSlice) UnmarshalJSON(data []byte) error {
	// 先尝试按数组解析
	var arr []string
	if err := json.Unmarshal(data, &arr); err == nil {
		*f = arr
		return nil
	}
	// 退回到字符串解析
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if s == "" {
		*f = []string{}
	} else {
		*f = strings.Split(s, ",")
		for i := range *f {
			(*f)[i] = strings.TrimSpace((*f)[i])
		}
	}
	return nil
}

// ===== Bug 常量 =====

const (
	BugStatusNew       = "new"
	BugStatusHandling  = "handling"
	BugStatusResolved  = "resolved"
	BugStatusClosed    = "closed"
	BugStatusReopened  = "reopened"
	BugStatusSuspended = "suspended"
)

const (
	BugSeverityBlocker  = "blocker"
	BugSeverityCritical = "critical"
	BugSeverityMajor    = "major"
	BugSeverityMinor    = "minor"
	BugSeverityTrivial  = "trivial"
)

var bugStatusTransitions = map[string][]string{
	BugStatusNew:       {BugStatusHandling, BugStatusResolved, BugStatusSuspended},
	BugStatusHandling:  {BugStatusResolved, BugStatusSuspended},
	BugStatusResolved:  {BugStatusClosed, BugStatusReopened, BugStatusSuspended},
	BugStatusClosed:    {BugStatusReopened},
	BugStatusReopened:  {BugStatusResolved, BugStatusSuspended},
	BugStatusSuspended: {BugStatusHandling, BugStatusResolved},
}

// IsValidBugStatusTransition 校验状态流转是否合法
func IsValidBugStatusTransition(from, to string) bool {
	validTos, ok := bugStatusTransitions[from]
	if !ok {
		return false
	}
	for _, t := range validTos {
		if t == to {
			return true
		}
	}
	return false
}

// AllowedBugStatusTransitions 返回当前状态允许流转到的状态副本。
func AllowedBugStatusTransitions(status string) []string {
	values := bugStatusTransitions[status]
	return append([]string(nil), values...)
}

// ===== Bug 请求类型 =====

type CreateBugReq struct {
	Title                    string              `json:"title"`
	Description              string              `json:"description"`
	Severity                 string              `json:"severity"`
	BugType                  string              `json:"bugType"`
	ClientType               FlexibleStringSlice `json:"clientType"`
	DiscoveryMethod          string              `json:"discoveryMethod"`
	DiscoveryPhase           string              `json:"discoveryPhase"`
	Reproducible             string              `json:"reproducible,optional"`
	AutoSource               string              `json:"autoSource,optional"`
	ExpectedResult           string              `json:"expectedResult,optional"`
	ActualResult             string              `json:"actualResult,optional"`
	ProjectId                string              `json:"projectId"`
	SpaceId                  string              `json:"spaceId,optional"`
	PrimaryBusinessId        string              `json:"primaryBusinessId"`
	CollaborationBusinessIds []string            `json:"collaborationBusinessIds,optional"`
	RequirementId            string              `json:"requirementId,optional"`
	DiscovererId             string              `json:"discovererId,optional"`
	AssigneeUserIds          []string            `json:"assigneeUserIds"`
	Watchers                 []string            `json:"watchers,optional"`
	IterationId              string              `json:"iterationId,optional"`
}

type UpdateBugReq struct {
	Title                    string              `json:"title,optional"`
	Description              string              `json:"description,optional"`
	Severity                 string              `json:"severity,optional"`
	BugType                  string              `json:"bugType,optional"`
	ClientType               FlexibleStringSlice `json:"clientType,optional"`
	DiscoveryMethod          string              `json:"discoveryMethod,optional"`
	DiscoveryPhase           string              `json:"discoveryPhase,optional"`
	Reproducible             string              `json:"reproducible,optional"`
	AutoSource               string              `json:"autoSource,optional"`
	ExpectedResult           string              `json:"expectedResult,optional"`
	ActualResult             string              `json:"actualResult,optional"`
	RequirementId            *string             `json:"requirementId,optional"`
	PrimaryBusinessId        string              `json:"primaryBusinessId,optional"`
	CollaborationBusinessIds *[]string           `json:"collaborationBusinessIds,optional"`
	AssigneeUserIds          []string            `json:"assigneeUserIds,optional"`
	Watchers                 *[]string           `json:"watchers,optional"`
	IterationId              *string             `json:"iterationId,optional"`
	// 缺陷根因（纯文本）。nil 不动，空串清空。
	Note *string `json:"note,optional"`
	// 解决结果，只改 resolution.reason，不动其他键。nil 不动，空串清空。
	ResolutionReason *string `json:"resolutionReason,optional"`
	// 复盘字段逐字段 patch：缺省不动、null 清空、其余按 BugRetrospective 同名键校验后覆盖。
	Retrospective map[string]json.RawMessage `json:"retrospective,optional"`
}

// BugRetrospective 线上问题复盘（bugs.retrospective JSONB）。
// 缺陷根因走 bugs.note，解决结果走 bugs.resolution.reason，不在这里重复存。
type BugRetrospective struct {
	MissedReport        *bool    `json:"missedReport,omitempty"`
	MissedTest          *bool    `json:"missedTest,omitempty"`
	NotMissedTestReason string   `json:"notMissedTestReason,omitempty"`
	ImpactScope         string   `json:"impactScope,omitempty"`
	CodeImages          string   `json:"codeImages,omitempty"`
	CodeReviewerIds     []string `json:"codeReviewerIds,omitempty"`
	Occurrence          string   `json:"occurrence,omitempty"`
	Solution            string   `json:"solution,omitempty"`
	Improvement         string   `json:"improvement,omitempty"`
}

// BugNotMissedTestReasonOptions 「不属于漏测的原因」枚举真源（与 enum_configs 种子保持一致）。
var BugNotMissedTestReasonOptions = []struct{ Key, Label string }{
	{"found_on_release", "上线过程中发现并解决，未造成生产影响"},
	{"internal_found_no_impact", "RD 或 QC 发现的线上问题，未造成影响"},
	{"agreed_prod_test", "多方同意在生产环境测试"},
	{"hidden_design_defect", "隐藏设计缺陷（用例评审未发现）"},
	{"rare_condition", "低概率条件组合才出现（代码耦合）"},
	{"legacy_6m", "6 个月前代码变更的历史问题"},
	{"compat_not_required", "兼容性测试策略未要求覆盖"},
	{"no_prod_impact", "未对生产造成影响"},
	{"phase_one_minor", "一期项目，生产影响轻微"},
	{"efficiency_over_quality", "战略上以效率换质量"},
}

type UpdateBugStatusReq struct {
	Status     string         `json:"status"`
	Resolution *BugResolution `json:"resolution,optional"`
	Note       string         `json:"note,optional"`
}

type BugsQuery struct {
	SpaceId           string `form:"spaceId,optional"`
	ProjectId         string `form:"projectId,optional"`
	RequirementId     string `form:"requirementId,optional"`
	Status            string `form:"status,optional"`
	NotInStatus       string `form:"noInStatus,optional"`
	Severity          string `form:"severity,optional"`
	BugType           string `form:"bugType,optional"`
	ClientType        string `form:"clientType,optional"`
	DiscoveryMethod   string `form:"discoveryMethod,optional"`
	DiscoveryPhase    string `form:"discoveryPhase,optional"`
	PrimaryBusinessId string `form:"primaryBusinessId,optional"`
	AssigneeId        string `form:"assigneeId,optional"`
	DiscovererId      string `form:"discovererId,optional"`
	Keyword           string `form:"keyword,optional"`
	Note              string `form:"note,optional"`
	SortBy            string `form:"sortBy,optional"`
	SortOrder         string `form:"sortOrder,optional"`
	Mine              bool   `form:"mine,optional"`
	Page              int    `form:"page,optional"`
	PageSize          int    `form:"pageSize,optional"`
	UpdatedAtFrom     int64  `form:"updatedAtFrom,optional"`
	UpdatedAtTo       int64  `form:"updatedAtTo,optional"`
	CreatedById       string `form:"createdById,optional"`
	CreatedAtFrom     int64  `form:"createdAtFrom,optional"`
	CreatedAtTo       int64  `form:"createdAtTo,optional"`
}

type BugSummaryReq struct {
	SpaceId           string `json:"spaceId,optional"`
	ProjectId         string `json:"projectId,optional"`
	RequirementId     string `json:"requirementId,optional"`
	Status            string `json:"status,optional"`
	Severity          string `json:"severity,optional"`
	BugType           string `json:"bugType,optional"`
	ClientType        string `json:"clientType,optional"`
	DiscoveryMethod   string `json:"discoveryMethod,optional"`
	DiscoveryPhase    string `json:"discoveryPhase,optional"`
	PrimaryBusinessId string `json:"primaryBusinessId,optional"`
	AssigneeId        string `json:"assigneeId,optional"`
	DiscovererId      string `json:"discovererId,optional"`
	Keyword           string `json:"keyword,optional"`
	Mine              bool   `json:"mine,optional"`
}

type RemindBugReq struct {
	Note string `json:"note,optional"`
}

// ===== Bug 响应类型 =====

type BugResolution struct {
	Reason           string  `json:"reason,omitempty"`
	Version          string  `json:"version,omitempty"`
	Note             string  `json:"note,omitempty"`
	FixerId          string  `json:"fixerId,omitempty"`
	FixerName        string  `json:"fixerName,omitempty"`
	FixDurationHours float64 `json:"fixDurationHours,omitempty"`
}

type WatcherSummary struct {
	Id        string `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type AssigneeInfo struct {
	UserId    string `json:"userId"`
	UserName  string `json:"userName"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type BugData struct {
	Id                         string            `json:"id"`
	BugNo                      string            `json:"bugNo"`
	Title                      string            `json:"title"`
	Description                string            `json:"description"`
	Severity                   string            `json:"severity"`
	BugType                    string            `json:"bugType"`
	ClientType                 []string          `json:"clientType"`
	DiscoveryMethod            string            `json:"discoveryMethod"`
	DiscoveryPhase             string            `json:"discoveryPhase"`
	Reproducible               string            `json:"reproducible"`
	AutoSource                 string            `json:"autoSource"`
	ExpectedResult             string            `json:"expectedResult"`
	ActualResult               string            `json:"actualResult"`
	Status                     string            `json:"status"`
	Resolution                 *BugResolution    `json:"resolution,omitempty"`
	ProjectId                  string            `json:"projectId"`
	ProjectName                string            `json:"projectName"`
	PrimaryBusinessId          string            `json:"primaryBusinessId"`
	PrimaryBusinessName        string            `json:"primaryBusinessName"`
	CollaborationBusinessIds   []string          `json:"collaborationBusinessIds"`
	CollaborationBusinessNames []string          `json:"collaborationBusinessNames"`
	RequirementId              string            `json:"requirementId,omitempty"`
	RequirementTitle           string            `json:"requirementTitle,omitempty"`
	RequirementNo              string            `json:"requirementNo,omitempty"`
	IterationId                *string           `json:"iterationId"`
	WorkItemIds                []string          `json:"workItemIds,omitempty"`
	Watchers                   []WatcherSummary  `json:"watchers,omitempty"`
	Attachments                []AttachmentData  `json:"attachments,omitempty"`
	DiscovererId               string            `json:"discovererId,omitempty"`
	DiscovererName             string            `json:"discovererName,omitempty"`
	DiscovererAvatarURL        string            `json:"discovererAvatarUrl,omitempty"`
	CreatedById                string            `json:"createdById,omitempty"`
	CreatedByName              string            `json:"createdByName,omitempty"`
	CreatedByAvatarURL         string            `json:"createdByAvatarUrl,omitempty"`
	AssigneeUserIds            []string          `json:"assigneeUserIds,omitempty"`
	Assignees                  []AssigneeInfo    `json:"assignees,omitempty"`
	FixerId                    string            `json:"fixerId,omitempty"`
	FixerName                  string            `json:"fixerName,omitempty"`
	FixerAvatarURL             string            `json:"fixerAvatarUrl,omitempty"`
	FixDurationHours           *float64          `json:"fixDurationHours,omitempty"`
	ResolvedAt                 *string           `json:"resolvedAt,omitempty"`
	ClosedAt                   *string           `json:"closedAt,omitempty"`
	Note                       string            `json:"note,omitempty"`
	Retrospective              *BugRetrospective `json:"retrospective,omitempty"`
	CodeReviewers              []AssigneeInfo    `json:"codeReviewers,omitempty"`
	CreatedAt                  string            `json:"createdAt"`
	UpdatedAt                  string            `json:"updatedAt"`
	Tags                       []Tag             `json:"tags"`
}

type BugListItemData struct {
	Id                  string         `json:"id"`
	BugNo               string         `json:"bugNo"`
	Title               string         `json:"title"`
	Severity            string         `json:"severity"`
	BugType             string         `json:"bugType"`
	ClientType          []string       `json:"clientType"`
	Status              string         `json:"status"`
	Assignees           []AssigneeInfo `json:"assignees,omitempty"`
	PrimaryBusinessName string         `json:"primaryBusinessName,omitempty"`
	RequirementId       string         `json:"requirementId,omitempty"`
	RequirementNo       string         `json:"requirementNo,omitempty"`
	IterationId         *string        `json:"iterationId"`
	ProjectName         string         `json:"projectName,omitempty"`
	WorkItemId          *string        `json:"workItemId,omitempty"`
	ResolvedAt          *string        `json:"resolvedAt,omitempty"`
	ClosedAt            *string        `json:"closedAt,omitempty"`
	Note                string         `json:"note,omitempty"`
	CreatedAt           string         `json:"createdAt"`
	UpdatedAt           string         `json:"updatedAt"`
	Tags                []Tag          `json:"tags"`
}

type BugSummaryData struct {
	Total       int `json:"total"`
	Unresolved  int `json:"unresolved"`
	Critical    int `json:"critical"`
	Closed      int `json:"closed"`
	MyCompleted int `json:"myCompleted"`
}

type BugsPageData struct {
	List     []BugListItemData `json:"list"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
	Total    int               `json:"total"`
	HasMore  bool              `json:"hasMore"`
}

type RequirementBugsData struct {
	List  []BugListItemData `json:"list"`
	Total int               `json:"total"`
}

type RemindBugData struct {
	Sent           bool   `json:"sent"`
	TargetUserId   string `json:"targetUserId"`
	TargetUserName string `json:"targetUserName"`
}

type BugResp struct {
	Code    int     `json:"code"`
	Message string  `json:"message"`
	Data    BugData `json:"data"`
}

type BugsPageResp struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Data    BugsPageData `json:"data"`
}

type RequirementBugsResp struct {
	Code    int                 `json:"code"`
	Message string              `json:"message"`
	Data    RequirementBugsData `json:"data"`
}

type RemindBugResp struct {
	Code    int           `json:"code"`
	Message string        `json:"message"`
	Data    RemindBugData `json:"data"`
}

type BugSummaryResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    BugSummaryData `json:"data"`
}

type BugDocument struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title,omitempty"`
	SourceURL string `json:"source_url,omitempty"`
	FileName  string `json:"file_name,omitempty"`
	Format    string `json:"format,omitempty"`
	MimeType  string `json:"mime_type,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	CreatedAt int64  `json:"created_at,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
}

type CreateBugDocumentLinkRequest struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

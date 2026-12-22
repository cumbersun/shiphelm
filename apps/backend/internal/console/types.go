// Package console owns internal-console authorization, isolated from product roles.
package console

import (
	"sort"
	"time"
)

var moduleKeys = []string{"announcements", "releases", "help", "feedback", "analytics", "harness", "mcp-statistics"}

type Error struct {
	Status  int
	Reason  string
	Message string
}

func (e *Error) Error() string                         { return e.Message }
func problem(status int, reason, message string) error { return &Error{status, reason, message} }

type User struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	AccountLabel     string `json:"accountLabel"`
	AvatarURL        string `json:"avatarUrl,omitempty"`
	AccountAvailable bool   `json:"accountAvailable"`
	MembershipStatus string `json:"membershipStatus,omitempty"`
}
type Member struct {
	RecordAuthors    `gorm:"embedded"`
	User             User      `json:"user" gorm:"-"`
	Role             string    `json:"role"`
	Status           string    `json:"status"`
	ModuleKeys       []string  `json:"moduleKeys" gorm:"-"`
	Version          int64     `json:"version"`
	AccountAvailable bool      `json:"accountAvailable"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}
type Me struct {
	User              User     `json:"user" gorm:"-"`
	Role              string   `json:"role"`
	ModuleKeys        []string `json:"moduleKeys" gorm:"-"`
	MembershipVersion int64    `json:"membershipVersion"`
}
type Mutation struct {
	Role            string   `json:"role"`
	Status          string   `json:"status"`
	ModuleKeys      []string `json:"moduleKeys" gorm:"-"`
	ExpectedVersion int64    `json:"expectedVersion"`
}

func (m Mutation) Validate() error {
	if (m.Role != "admin" && m.Role != "member") || (m.Status != "active" && m.Status != "disabled") {
		return problem(400, "INVALID_ARGUMENT", "后台身份或访问状态无效")
	}
	seen := map[string]bool{}
	for _, key := range m.ModuleKeys {
		valid := false
		for _, known := range moduleKeys {
			if known == key {
				valid = true
			}
		}
		if !valid {
			return problem(400, "UNKNOWN_MODULE", "未知业务模块")
		}
		if seen[key] {
			return problem(400, "INVALID_ARGUMENT", "模块不能重复")
		}
		seen[key] = true
	}
	return nil
}
func EffectiveModules(role string, explicit []string) []string {
	result := []string{}
	if role == "admin" {
		return append(result, moduleKeys...)
	}
	return append(result, explicit...)
}
func canonical(keys []string) []string {
	out := append([]string{}, keys...)
	sort.Strings(out)
	return out
}

type Snapshot struct {
	Role       string   `json:"role"`
	Status     string   `json:"status"`
	ModuleKeys []string `json:"moduleKeys" gorm:"-"`
	Version    int64    `json:"version"`
}
type Audit struct {
	ActorAvatarURL  string    `json:"actorAvatarUrl,omitempty" gorm:"-"`
	TargetAvatarURL string    `json:"targetAvatarUrl,omitempty" gorm:"-"`
	ID              string    `json:"id"`
	OperationID     string    `json:"operationId"`
	ModuleKey       string    `json:"moduleKey"`
	Action          string    `json:"action"`
	ResourceType    string    `json:"resourceType"`
	ResourceID      string    `json:"resourceId"`
	ActorID         *string   `json:"actorId"`
	ActorLabel      string    `json:"actorLabel"`
	TargetLabel     string    `json:"targetLabel"`
	Source          string    `json:"source"`
	CreatedAt       time.Time `json:"createdAt"`
	Summary         string    `json:"summary"`
	SchemaVersion   int       `json:"schemaVersion"`
	BeforeState     any       `json:"beforeState,omitempty" gorm:"-"`
	AfterState      any       `json:"afterState" gorm:"-"`
	RequestID       string    `json:"requestId,omitempty"`
}
type Page[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
}
type Filters struct {
	Q, Role, Status, ActorID, ResourceType, ResourceID, Action string
	From, To                                                   *time.Time
	Page, PageSize                                             int
}

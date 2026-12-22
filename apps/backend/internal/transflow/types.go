package transflow

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type AssociationStatus string

const (
	AssociationUnknown  AssociationStatus = "UNKNOWN"
	AssociationActive   AssociationStatus = "ACTIVE"
	AssociationUnlinked AssociationStatus = "UNLINKED"
	OperationLink                         = "LINK"
	OperationUnlink                       = "UNLINK"
)

var terminalStatuses = map[string]struct{}{
	"COMPLETED":  {},
	"TERMINATED": {},
	"CANCELLED":  {},
}

var terminalStatusLabels = map[string]struct{}{
	"已完成": {},
	"已终止": {},
	"已取消": {},
	"完成":  {},
	"终止":  {},
	"取消":  {},
}

var (
	knownNonTerminalStatuses = map[string]struct{}{
		"TRANSLATING": {},
	}
	observedUnknownStatuses sync.Map
)

func InferFinal(statusCode string) bool {
	_, ok := terminalStatuses[strings.ToUpper(strings.TrimSpace(statusCode))]
	return ok
}

func InferFinalStatus(statusCode, statusLabel string) bool {
	if InferFinal(statusCode) {
		return true
	}
	normalizedLabel := strings.ToUpper(strings.TrimSpace(statusLabel))
	if _, ok := terminalStatuses[normalizedLabel]; ok {
		return true
	}
	_, ok := terminalStatusLabels[strings.TrimSpace(statusLabel)]
	return ok
}

// FirstUnknownStatus reports an unrecognised status once per process. Unknown
// values remain non-final, so the compensation worker keeps refreshing them.
func FirstUnknownStatus(statusCode string) bool {
	statusCode = strings.ToUpper(strings.TrimSpace(statusCode))
	if statusCode == "" || InferFinal(statusCode) {
		return false
	}
	if _, ok := knownNonTerminalStatuses[statusCode]; ok {
		return false
	}
	_, loaded := observedUnknownStatuses.LoadOrStore(statusCode, struct{}{})
	return !loaded
}

type UserRef struct {
	UserKey string   `json:"user_key"`
	Roles   []string `json:"roles"`
}

func NormalizeUsers(users []UserRef) []UserRef {
	merged := make(map[string]map[string]struct{}, len(users))
	for _, user := range users {
		key := strings.TrimSpace(user.UserKey)
		if key == "" {
			continue
		}
		roles := merged[key]
		if roles == nil {
			roles = map[string]struct{}{}
			merged[key] = roles
		}
		for _, role := range user.Roles {
			role = strings.TrimSpace(role)
			if role != "" {
				roles[role] = struct{}{}
			}
		}
	}
	keys := make([]string, 0, len(merged))
	for key := range merged {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]UserRef, 0, len(keys))
	for _, key := range keys {
		roles := make([]string, 0, len(merged[key]))
		for role := range merged[key] {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		result = append(result, UserRef{UserKey: key, Roles: roles})
	}
	return result
}

type NamedCode struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type OrderUser struct {
	UserKey string `json:"user_key,omitempty"`
	OpenID  string `json:"openId,omitempty"`
	Name    string `json:"name,omitempty"`
}

type OrderSnapshot struct {
	TaskTitle        string     `json:"taskTitle"`
	TaskTypeCode     string     `json:"taskTypeCode,omitempty"`
	StatusCode       string     `json:"statusCode"`
	ExpectedDeadline *time.Time `json:"expectedDeadline"`
	CompletedAt      *time.Time `json:"completedAt"`
	MCMOwner         *OrderUser `json:"mcmOwner"`
	Creator          *OrderUser `json:"creator"`
	DetailURL        string     `json:"detailUrl"`
	CreatedAt        time.Time  `json:"createdAt"`
}

type Snapshot struct {
	RequirementID     string            `json:"requirementId,omitempty"`
	OrderID           string            `json:"orderId,omitempty"`
	AssociationStatus AssociationStatus `json:"associationStatus"`
	UpdatedAt         time.Time         `json:"updatedAt"`
	Order             OrderSnapshot     `json:"order"`
	LinkedAt          *time.Time        `json:"linkedAt"`
	UnlinkedAt        *time.Time        `json:"unlinkedAt"`
	TaskTypeLabel     string            `json:"-"`
	StatusLabel       string            `json:"-"`
}

func (s Snapshot) Validate(allowedHost string) error {
	if !ValidIdentifier(s.RequirementID, 128) || !ValidIdentifier(s.OrderID, 128) {
		return errors.New("requirementId and orderId are required")
	}
	if s.AssociationStatus != AssociationActive && s.AssociationStatus != AssociationUnlinked {
		return fmt.Errorf("invalid associationStatus %q", s.AssociationStatus)
	}
	if s.AssociationStatus == AssociationActive && (s.LinkedAt == nil || s.UnlinkedAt != nil) {
		return errors.New("ACTIVE snapshot requires linkedAt and forbids unlinkedAt")
	}
	if s.AssociationStatus == AssociationUnlinked && s.UnlinkedAt == nil {
		return errors.New("UNLINKED snapshot requires unlinkedAt")
	}
	if s.UpdatedAt.IsZero() || s.Order.CreatedAt.IsZero() {
		return errors.New("updatedAt and order.createdAt are required")
	}
	if _, offset := s.UpdatedAt.Zone(); offset != 0 || s.UpdatedAt.Nanosecond()%int(time.Millisecond) != 0 {
		return errors.New("updatedAt must be UTC with millisecond precision")
	}
	if err := validateOrderSnapshot(s.Order, allowedHost); err != nil {
		return err
	}
	return nil
}

func validateOrderSnapshot(order OrderSnapshot, allowedHost string) error {
	if !ValidIdentifier(order.TaskTitle, 512) || !ValidIdentifier(order.StatusCode, 64) {
		return errors.New("order.taskTitle and order.statusCode are required")
	}
	if order.TaskTypeCode != "" && !ValidIdentifier(order.TaskTypeCode, 64) {
		return errors.New("order.taskTypeCode is invalid")
	}
	if order.CreatedAt.IsZero() {
		return errors.New("order.createdAt is required")
	}
	for _, user := range []*OrderUser{order.MCMOwner, order.Creator} {
		if user != nil && !ValidIdentifier(user.UserKey, 128) {
			return errors.New("order user_key is invalid")
		}
	}
	return validateDetailURL(order.DetailURL, allowedHost)
}

func ValidIdentifier(value string, maxLength int) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxLength {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

// ValidOrderID rejects URI reserved characters that would split the Transflow
// path (for example "&") onto a session-auth route and surface as HTTP 401.
func ValidOrderID(value string) bool {
	if !ValidIdentifier(value, 128) {
		return false
	}
	if strings.ContainsAny(value, "&?#=/%+\\") {
		return false
	}
	return true
}

func validateDetailURL(raw, allowedHost string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("order.detailUrl must be an absolute HTTPS URL")
	}
	if allowedHost != "" && !strings.EqualFold(u.Hostname(), allowedHost) {
		return errors.New("order.detailUrl host is not allowed")
	}
	return nil
}

type ListItem struct {
	OrderID           string     `json:"orderId"`
	TaskTitle         string     `json:"taskTitle"`
	TaskType          NamedCode  `json:"taskType"`
	Status            NamedCode  `json:"status"`
	ExpectedDeadline  *time.Time `json:"expectedDeadline"`
	MCMOwner          *OrderUser `json:"mcmOwner"`
	Creator           string     `json:"creator,omitempty"`
	RequirementSource string     `json:"requirementSource,omitempty"`
	RequirementID     string     `json:"requirementId,omitempty"`
	RequirementURL    string     `json:"requirementUrl,omitempty"`
	DetailURL         string     `json:"detailUrl"`
	CreatedAt         time.Time  `json:"createdAt"`
}

type Pagination struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"pageSize"`
	TotalItems int64 `json:"totalItems"`
	TotalPages int   `json:"totalPages"`
	HasNext    bool  `json:"hasNext"`
}

type ListResult struct {
	Items      []ListItem `json:"items"`
	Pagination Pagination `json:"pagination"`
}

type RelationResult struct {
	Task CallbackTask `json:"task"`
}

package agentcredential

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	AuthModePlatformSession = "platform_session"
	AuthModeAPICredential   = "api_credential"

	ScopeCodriveRead  = "codrive:read"
	ScopeCodriveWrite = "codrive:write"
	// ScopeCaseWorkingRead 用例集 working 视图读取（§4.2）：api_credential 模式下
	// codrive.case_set.get view=working 需持有；创建者对自建 DRAFT 集合例外。
	ScopeCaseWorkingRead = "case:working-read"
	ScopeBugRead         = "codrive:bug:read"
	// Static SQL predicate: never interpolate caller-controlled scope values.
	BugReadScopePredicate = `scopes @> '["codrive:bug:read"]'::jsonb`

	CredentialStatusActive   = "active"
	CredentialStatusDisabled = "disabled"
	CredentialStatusRevoked  = "revoked"

	secretPrefix = "amcp"
)

var errInvalidScope = errors.New("invalid api credential scope")

func ValidateScopes(scopes []string) error {
	for _, scope := range scopes {
		switch strings.TrimSpace(scope) {
		case ScopeCodriveRead, ScopeCodriveWrite, ScopeCaseWorkingRead:
			continue
		case "":
			return fmt.Errorf("%w: scope must not be empty", errInvalidScope)
		default:
			return fmt.Errorf("%w: %s", errInvalidScope, strings.TrimSpace(scope))
		}
	}
	return nil
}

func NormalizeScopes(scopes []string) []string {
	// Privileged credentials never inherit the personal default or general scopes.
	if HasBugReadScope(scopes) {
		if IsBugReadOnly(scopes) {
			return []string{ScopeBugRead}
		}
		return nil
	}
	normalized := make(map[string]struct{}, len(scopes)+2)
	for _, scope := range scopes {
		switch strings.TrimSpace(scope) {
		case ScopeCodriveRead:
			normalized[ScopeCodriveRead] = struct{}{}
		case ScopeCodriveWrite:
			normalized[ScopeCodriveWrite] = struct{}{}
		case ScopeCaseWorkingRead:
			normalized[ScopeCaseWorkingRead] = struct{}{}
		}
	}
	if len(normalized) == 0 {
		normalized[ScopeCodriveRead] = struct{}{}
	}
	if _, hasWrite := normalized[ScopeCodriveWrite]; hasWrite {
		normalized[ScopeCodriveRead] = struct{}{}
	}
	result := make([]string, 0, len(normalized))
	for _, scope := range []string{ScopeCodriveRead, ScopeCodriveWrite, ScopeCaseWorkingRead} {
		if _, ok := normalized[scope]; ok {
			result = append(result, scope)
		}
	}
	return result
}

func HasBugReadScope(scopes []string) bool {
	for _, scope := range scopes {
		if strings.TrimSpace(scope) == ScopeBugRead {
			return true
		}
	}
	return false
}

func IsBugReadOnly(scopes []string) bool {
	return len(scopes) == 1 && strings.TrimSpace(scopes[0]) == ScopeBugRead
}

func NormalizeAllowedClients(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	sort.Strings(result)
	return result
}

func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(secret)))
	return hex.EncodeToString(sum[:])
}

func GenerateSecret(credentialID string) (secret string, displayPrefix string, err error) {
	canonicalID, err := canonicalCredentialID(credentialID)
	if err != nil {
		return "", "", err
	}
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", fmt.Errorf("generate api credential secret: %w", err)
	}
	publicID := strings.ReplaceAll(canonicalID, "-", "")
	secret = fmt.Sprintf("%s_%s_%s", secretPrefix, publicID, hex.EncodeToString(randomBytes))
	displayPrefix = secret
	if len(displayPrefix) > 20 {
		displayPrefix = displayPrefix[:20]
	}
	return secret, displayPrefix, nil
}

func ParseCredentialID(secret string) string {
	parts := strings.Split(strings.TrimSpace(secret), "_")
	if len(parts) != 3 || parts[0] != secretPrefix {
		return ""
	}
	id, err := canonicalCredentialID(parts[1])
	if err != nil {
		return ""
	}
	return id
}

// HasSecretPrefix lets the auth router distinguish API credentials without
// sending malformed or revoked credential material to the platform SSO.
func HasSecretPrefix(secret string) bool {
	prefix := strings.ToLower(strings.TrimSpace(secret))
	return strings.HasPrefix(prefix, secretPrefix+"_") || strings.HasPrefix(prefix, secretPrefix+"-")
}

func IsAllowedClient(allowedClients []string, clientID string) bool {
	if len(allowedClients) == 0 {
		return true
	}
	trimmed := strings.TrimSpace(clientID)
	if trimmed == "" {
		return false
	}
	for _, allowed := range allowedClients {
		if strings.TrimSpace(allowed) == trimmed {
			return true
		}
	}
	return false
}

func canonicalCredentialID(raw string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid credential id: %w", err)
	}
	return parsed.String(), nil
}

// ---- REQ-3036 个人访问凭证 ----
//
// credential_type 把"内部系统集成用的长期凭证"（Multica / limen / abee 等）与
// "用户自己在外部 Agent 客户端使用的个人凭证"分开：个人接入中心只列出、只管理
// personal，system 一律按不存在处理。该列不参与鉴权，加它不影响任何存量凭证。

const (
	CredentialTypeSystem   = "system"
	CredentialTypePersonal = "personal"

	// MaxPersonalCredentials 每个用户未删除的个人凭证上限（PRD FR-07）。
	MaxPersonalCredentials = 5
	// DefaultPersonalExpiryDays 创建时未指定有效期的默认值（PRD FR-05）。
	DefaultPersonalExpiryDays = 90
	// MaxPersonalCredentialNameLength 名称最大长度，按字符数而不是字节数。
	MaxPersonalCredentialNameLength = 50
)

var errInvalidCredentialName = errors.New("invalid api credential name")

// IsAllowedPersonalExpiryDays 个人凭证只接受 30 / 90 / 180 天，不支持自定义日期与续期。
func IsAllowedPersonalExpiryDays(days int) bool {
	return days == 30 || days == 90 || days == 180
}

// ValidatePersonalCredentialName 校验名称：去首尾空格后 1–50 个字符，
// 只允许字母（含中文）、数字、空格、'-'、'_'。
func ValidatePersonalCredentialName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("%w: name is required", errInvalidCredentialName)
	}
	if utf8.RuneCountInString(trimmed) > MaxPersonalCredentialNameLength {
		return fmt.Errorf("%w: name must not exceed %d characters", errInvalidCredentialName, MaxPersonalCredentialNameLength)
	}
	for _, r := range trimmed {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("%w: name only allows letters, digits, spaces, '-' and '_'", errInvalidCredentialName)
	}
	return nil
}

// NormalizeCredentialName 名称唯一性口径：去首尾空格 + 忽略大小写，
// 与数据库的部分唯一索引 lower(btrim(name)) 保持一致。
func NormalizeCredentialName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

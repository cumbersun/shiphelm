// Package providersetup owns bounded CLI preparation jobs. Business Run state
// remains in the existing conversation supervisor and platform backend.
package providersetup

import (
	"context"
	"errors"
	"time"
)

type Runtime struct {
	BinaryPath   string `json:"binary_path"`
	Version      string `json:"version"`
	Source       string `json:"source"`
	Identity     string `json:"identity"`
	AuthStrategy string `json:"auth_strategy"`
	ConfigDir    string `json:"config_dir"`
}

type Installation struct {
	State   string `json:"state"`
	Source  string `json:"source,omitempty"`
	Version string `json:"version,omitempty"`
}
type Authentication struct {
	State     string    `json:"state"`
	Scope     string    `json:"scope,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitempty"`
}
type AuthorizationPrompt struct {
	URL       string     `json:"url,omitempty"`
	Code      string     `json:"code,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}
type Snapshot struct {
	Provider       string         `json:"provider"`
	Revision       int64          `json:"revision"`
	Installation   Installation   `json:"installation"`
	Authentication Authentication `json:"authentication"`
	Readiness      string         `json:"readiness"`
	NextAction     string         `json:"next_action,omitempty"`
	ErrorCode      string         `json:"error_code,omitempty"`
	Job            *Job           `json:"job"`
}
type Job struct {
	ID            string               `json:"id"`
	Provider      string               `json:"provider"`
	Action        string               `json:"action"`
	RequestID     string               `json:"client_request_id"`
	Status        string               `json:"status"`
	Phase         string               `json:"phase"`
	Revision      int64                `json:"revision"`
	ErrorCode     string               `json:"error_code,omitempty"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	Deadline      time.Time            `json:"deadline"`
	Authorization *AuthorizationPrompt `json:"authorization,omitempty"`
}

func (j Job) Terminal() bool {
	return j.Status == "succeeded" || j.Status == "failed" || j.Status == "cancelled" || j.Status == "interrupted"
}

type Progress func(string, *AuthorizationPrompt)
type Driver interface {
	Discover(context.Context, Runtime) (Runtime, error)
	Install(context.Context, Progress) (Runtime, error)
	Check(context.Context, Runtime) (Authentication, error)
	Login(context.Context, Runtime, Progress) error
}
type Config struct {
	Scope            string
	Drivers          map[string]Driver
	Online           func() bool
	Acquire          func(string) (func(), error)
	Changed          func()
	CheckTimeout     time.Duration
	OperationTimeout time.Duration
}
type profile struct {
	Runtime        Runtime
	Authentication Authentication
	Revision       int64
	ErrorCode      string
}
type setupError string

func (e setupError) Error() string { return string(e) }

const ErrNotInstalled setupError = "not_installed"

func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var e setupError
	if errors.As(err, &e) {
		return string(e)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "operation_timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "operation_cancelled"
	}
	return "setup_failed"
}

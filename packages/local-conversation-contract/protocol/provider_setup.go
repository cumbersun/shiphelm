package protocol

const ProviderSetupCapability = "provider_setup_v1"

// ProviderSetupSummary excludes local paths, account details, jobs and credentials.
type ProviderSetupSummary struct {
	ProtocolVersion     int          `json:"protocol_version"`
	Actions             []string     `json:"actions"`
	InstallationState   string       `json:"installation_state"`
	AuthenticationState string       `json:"authentication_state"`
	Readiness           string       `json:"readiness"`
	CheckedAt           *RFC3339Time `json:"checked_at,omitempty"`
	ErrorCode           string       `json:"error_code,omitempty"`
}

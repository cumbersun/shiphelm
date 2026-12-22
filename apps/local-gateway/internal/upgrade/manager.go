package upgrade

import (
	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
)

// Legacy API adapter. Every entry uses the same durable, independent updater.
type Manager struct{}

func NewManager(_ *client.BackendClient) *Manager { return &Manager{} }
func (m *Manager) CLIUpgrade() (string, error) {
	job, err := maintenance.Start(maintenance.Request{Action: "update"})
	if err != nil {
		return "", err
	}
	return job.ID, nil
}
func (m *Manager) GetTask(id string) (*maintenance.Job, bool) {
	job := maintenance.Load(maintenance.Dir())
	return job, job != nil && job.ID == id
}

package server

import (
	"os"
	"path/filepath"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
)

func TestProviderSetupDefaultOffDoesNotCreateStore(t *testing.T) {
	home := t.TempDir()
	r, err := newProviderSetup(&config.Config{}, home, device.Credentials{}, nil, func() bool { return true }, nil)
	if err != nil || r != nil {
		t.Fatalf("default setup=%v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".shiphelm-gateway")); !os.IsNotExist(err) {
		t.Fatal("disabled setup created local state")
	}
}

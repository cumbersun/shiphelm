package config

import "testing"

func TestResourcePoolSyncConfValidatesExcludedBusinessBindingSpaceIDs(t *testing.T) {
	tests := []struct {
		name     string
		spaceIDs []string
		wantErr  bool
	}{
		{name: "valid UUID", spaceIDs: []string{"550e8400-e29b-41d4-a716-446655440000"}},
		{name: "empty list", spaceIDs: []string{}},
		{name: "blank ID", spaceIDs: []string{""}, wantErr: true},
		{name: "invalid UUID", spaceIDs: []string{"not-a-space-id"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf := ResourcePoolSyncConf{Enabled: true, ExcludedBusinessBindingSpaceIDs: tt.spaceIDs}
			err := conf.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

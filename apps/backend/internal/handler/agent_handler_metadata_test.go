package handler

import "testing"

func TestToAgentDTODefaultsCatalogMetadataForLegacyRows(t *testing.T) {
	dto := toAgentDTO(agentRow{Name: "legacy", ScopeType: "PRIVATE"}, agentOwner{Name: "owner"})
	if dto.Scene != "其他" {
		t.Fatalf("Scene = %q, want 其他", dto.Scene)
	}
	if dto.Version != "0.0.1" {
		t.Fatalf("Version = %q, want 0.0.1", dto.Version)
	}
	if dto.CallCount != 0 || dto.FavoriteCount != 0 {
		t.Fatalf("counts = (%d, %d), want (0, 0)", dto.CallCount, dto.FavoriteCount)
	}
}

func TestToAgentDTOKeepsPersistedCatalogMetadata(t *testing.T) {
	dto := toAgentDTO(agentRow{
		Scene: "需求设计", Version: "1.2.0", CallCount: 12, FavoriteCount: 4,
	}, agentOwner{})
	if dto.Scene != "需求设计" || dto.Version != "1.2.0" || dto.CallCount != 12 || dto.FavoriteCount != 4 {
		t.Fatalf("metadata was not preserved: %#v", dto)
	}
}

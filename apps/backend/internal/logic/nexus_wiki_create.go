package logic

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/nexus"
)

func createVerifiedNexusWiki(ctx context.Context, client *nexus.Client, displayName string) (*nexus.CreateWikiResponse, error) {
	displayName = strings.TrimSpace(displayName)
	resp, err := createNexusWikiWithFallback(ctx, client, displayName)
	if err != nil {
		return nil, err
	}
	wikiID := strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID))
	if wikiID == "" {
		return nil, fmt.Errorf("nexus wiki id is empty")
	}
	resp.ID = wikiID
	resp.WikiID = wikiID
	return resp, nil
}

func createNexusWikiWithFallback(ctx context.Context, client *nexus.Client, displayName string) (*nexus.CreateWikiResponse, error) {
	return client.CreateWiki(ctx, nexus.CreateWikiRequest{
		DisplayName:    strings.TrimSpace(displayName),
		Classification: "Business",
	})
}

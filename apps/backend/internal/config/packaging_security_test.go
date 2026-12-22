package config

import (
	"os"
	"strings"
	"testing"
)

func TestBackendImageDoesNotCopyLocalSecrets(t *testing.T) {
	b, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "COPY --from=build /gate/src/etc /app/etc") {
		t.Fatal("image copies entire configuration directory")
	}
	b, err = os.ReadFile("../../etc/aicp-local.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "-----BEGIN PRIVATE KEY-----") {
		t.Fatal("tracked configuration embeds private key")
	}
}

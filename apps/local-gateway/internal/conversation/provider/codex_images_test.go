package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCodexImageInputContract(t *testing.T) {
	input := codexTurnInput(RunInput{Prompt: "describe", ImagePaths: []string{"/tmp/a.png", "/tmp/b.jpg"}})
	raw, _ := json.Marshal(input)
	if len(input) != 3 || !strings.Contains(string(raw), `"type":"localImage"`) || input[1]["path"] != "/tmp/a.png" {
		t.Fatalf("not actual multimodal input: %s", raw)
	}
	if items := codexTurnInput(RunInput{ImagePaths: []string{"/tmp/a.png"}}); len(items) != 1 || items[0]["type"] != "localImage" {
		t.Fatal(items)
	}
}

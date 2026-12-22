/**
 * @file apps/local-gateway/internal/conversation/provider/fixture_test.go
 * @module local-conversation/provider
 * @description 校验 Provider 协议 fixture 覆盖流式、Session、恢复拒绝与终态事件。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProtocolFixtures(t *testing.T) {
	tests := []struct {
		name string
		want []string
	}{
		{name: "codex", want: []string{"session", "text", "tool_use", "tool_result", "usage", "completed", "resume_rejected"}},
		{name: "cursor", want: []string{"session", "text", "thinking", "tool_use", "tool_result", "usage", "completed", "resume_rejected"}},
		{name: "claude", want: []string{"session", "text", "thinking", "tool_use", "tool_result", "usage", "completed", "resume_rejected"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file, err := os.Open(filepath.Join("testdata", tt.name+".jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()

			seen := map[string]bool{}
			scanner := bufio.NewScanner(file)
			for scanner.Scan() {
				var event struct {
					FixtureKind string `json:"fixture_kind"`
				}
				if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
					t.Fatalf("invalid JSONL: %v", err)
				}
				seen[event.FixtureKind] = true
			}
			if err := scanner.Err(); err != nil {
				t.Fatal(err)
			}
			for _, kind := range tt.want {
				if !seen[kind] {
					t.Errorf("fixture missing %q", kind)
				}
			}
		})
	}
}

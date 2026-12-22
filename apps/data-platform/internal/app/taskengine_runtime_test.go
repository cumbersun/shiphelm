package app

import "testing"

func TestOpenAIEndpointFollowsConfiguredProtocol(t *testing.T) {
	tests := []struct {
		name            string
		baseURL         string
		useResponsesAPI bool
		want            string
	}{
		{name: "chat completions by default", baseURL: "https://gateway.test/v1/", want: "https://gateway.test/v1/chat/completions"},
		{name: "responses when enabled", baseURL: "https://gateway.test/v1/", useResponsesAPI: true, want: "https://gateway.test/v1/responses"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := openAIEndpoint(tt.baseURL, tt.useResponsesAPI); got != tt.want {
				t.Fatalf("openAIEndpoint() = %q, want %q", got, tt.want)
			}
		})
	}
}

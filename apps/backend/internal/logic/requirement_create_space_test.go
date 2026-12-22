package logic

import "testing"

func TestResolveRequirementCreateOwnershipSpaceID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name               string
		leadBusinessSpace  string
		requestSpace       string
		want               string
	}{
		{
			name:              "prefers lead business space",
			leadBusinessSpace: "space-daodao",
			requestSpace:      "space-totoro",
			want:              "space-daodao",
		},
		{
			name:              "falls back to request space",
			leadBusinessSpace: "  ",
			requestSpace:      "space-totoro",
			want:              "space-totoro",
		},
		{
			name:              "empty when neither provided",
			leadBusinessSpace: "",
			requestSpace:      "",
			want:              "",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := resolveRequirementCreateOwnershipSpaceID(tt.leadBusinessSpace, tt.requestSpace)
			if got != tt.want {
				t.Fatalf("resolveRequirementCreateOwnershipSpaceID() = %q, want %q", got, tt.want)
			}
		})
	}
}

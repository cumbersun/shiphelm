package storage

import "testing"

func TestObjectKeyFromPublicURL(t *testing.T) {
	tests := []struct {
		name     string
		rawURL   string
		template string
		want     string
		wantErr  bool
	}{
		{
			name:     "template with key marker",
			rawURL:   "https://cdn.example.com/assets/artifact/dev/shared/spec.md?version=1",
			template: "https://cdn.example.com/assets/{key}",
			want:     "artifact/dev/shared/spec.md",
		},
		{
			name:     "base url",
			rawURL:   "https://cdn.example.com/assets/artifact/dev/shared/notes.txt",
			template: "https://cdn.example.com/assets",
			want:     "artifact/dev/shared/notes.txt",
		},
		{
			name:     "foreign host",
			rawURL:   "https://evil.example.com/assets/artifact/dev/shared/spec.md",
			template: "https://cdn.example.com/assets/{key}",
			wantErr:  true,
		},
		{
			name:     "outside configured prefix",
			rawURL:   "https://cdn.example.com/private/spec.md",
			template: "https://cdn.example.com/assets/{key}",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ObjectKeyFromPublicURL(tt.rawURL, tt.template)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got key %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ObjectKeyFromPublicURL() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("ObjectKeyFromPublicURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

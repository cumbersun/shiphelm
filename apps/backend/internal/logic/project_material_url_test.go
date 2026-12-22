package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestBuildObjectStoragePublicURLUsesCOSVirtualHost(t *testing.T) {
	t.Parallel()

	got, err := buildObjectStoragePublicURL(config.ObjectStorageConf{
		Provider: "s3",
		Bucket:   "prod-tg-meegle-1366406945",
		Region:   "ap-tokyo",
		BaseURL:  "gate-codrive",
		Endpoint: "https://cos.ap-tokyo.myqcloud.com",
	}, "artifact/test/shared/file.md")
	if err != nil {
		t.Fatalf("provider s3 with bare BaseURL: %v", err)
	}
	if got != "https://prod-tg-meegle-1366406945.s3.ap-tokyo.amazonaws.com/artifact/test/shared/file.md" {
		t.Fatalf("s3 url = %q", got)
	}

	got, err = buildObjectStoragePublicURL(config.ObjectStorageConf{
		Provider: "cos",
		Bucket:   "prod-tg-meegle-1366406945",
		Region:   "ap-tokyo",
		BaseURL:  "gate-codrive",
		Endpoint: "https://cos.ap-tokyo.myqcloud.com",
	}, "artifact/test/shared/file.md")
	if err != nil {
		t.Fatalf("provider cos: %v", err)
	}
	want := "https://prod-tg-meegle-1366406945.cos.ap-tokyo.myqcloud.com/artifact/test/shared/file.md"
	if got != want {
		t.Fatalf("cos url = %q, want %q", got, want)
	}
}

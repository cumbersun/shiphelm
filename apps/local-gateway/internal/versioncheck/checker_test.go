package versioncheck

import (
	"context"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/upgrade"
	"gateai_aicp/apps/local-gateway/pkg/version"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFatalVersionInclusiveBoundary(t *testing.T) {
	old := version.Version
	defer func() { version.Version = old }()
	for _, tc := range []struct {
		current string
		blocked bool
	}{{"0.4.2", true}, {"0.4.3", true}, {"0.4.4", false}} {
		t.Run(tc.current, func(t *testing.T) {
			version.Version = tc.current
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"code":200,"data":{"latest_version":"0.4.5","warn_version":"0.4.4","fatal_version":"0.4.3","download_dir":"https://example.test/download"}}`)
			}))
			defer srv.Close()
			backend := client.NewBackendClient(srv.URL, time.Second)
			checker := NewChecker(backend, time.Minute)
			checker.checkOnce(context.Background())
			if checker.IsVersionTooLow() != tc.blocked {
				t.Errorf("blocked=%v want %v", checker.IsVersionTooLow(), tc.blocked)
			}
			automatic, _, err := upgrade.NewSafeUpgradeManager(backend).ShouldAutoUpgrade(context.Background())
			if err != nil || automatic != tc.blocked {
				t.Errorf("upgrade=%v err=%v", automatic, err)
			}
		})
	}
}

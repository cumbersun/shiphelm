package console

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func isolateGatewayCredentials(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
		"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ROLE_ARN", "AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI",
		"AWS_CONTAINER_AUTHORIZATION_TOKEN", "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "credentials"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func TestGatewayUsesContainerCredentialsDespiteLegacyKeys(t *testing.T) {
	for _, tc := range []struct{ name, key, secret string }{
		{"no static keys", "", ""},
		{"legacy static keys ignored", "legacy-key", "legacy-secret"},
		{"partial legacy key ignored", "legacy-key", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateGatewayCredentials(t)
			var fetched, signed atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/credentials" {
					fetched.Add(1)
					w.Header().Set("Content-Type", "application/json")
					json.NewEncoder(w).Encode(map[string]string{"AccessKeyId": "container-key", "SecretAccessKey": "container-secret", "Token": "container-session", "Expiration": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
					return
				}
				if !strings.Contains(r.Header.Get("Authorization"), "Credential=container-key/") || r.Header.Get("X-Amz-Security-Token") != "container-session" {
					t.Error("gateway request did not use container session credentials")
					w.WriteHeader(http.StatusForbidden)
					return
				}
				signed.Add(1)
				if r.URL.Query().Get("list-type") == "2" {
					if r.URL.Query().Get("prefix") != "test/codriver-gateway/" {
						t.Error("gateway list prefix changed")
					}
					w.Header().Set("Content-Type", "application/xml")
					io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>test/codriver-gateway/install/a.zip</Key><Size>3</Size></Contents></ListBucketResult>`)
				} else if r.Method == http.MethodGet {
					w.Header().Set("Content-Length", "3")
					io.WriteString(w, "zip")
				} else {
					io.Copy(io.Discard, r.Body)
				}
			}))
			defer server.Close()
			t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", server.URL+"/credentials")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			files, bucket, err := NewGatewayFiles(ctx, config.ObjectStorageConf{Enabled: true, Provider: "s3", Bucket: "packages", Region: "us-east-1", Endpoint: server.URL, AccessKey: tc.key, SecretKey: tc.secret})
			if err != nil {
				t.Fatal(err)
			}
			if bucket != "packages" {
				t.Fatal("bucket changed")
			}
			list, err := files.List(ctx, "test/codriver-gateway/", "")
			if err != nil || len(list.Items) != 1 {
				t.Fatalf("list failed: %v", err)
			}
			const key = "test/codriver-gateway/install/a.zip"
			if err = files.Put(ctx, key, strings.NewReader("zip"), 3, false, UploadMetadata{Version: "v1"}); err != nil {
				t.Fatal(err)
			}
			body, size, err := files.Get(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(body)
			body.Close()
			if err != nil || size != 3 || string(data) != "zip" {
				t.Fatal("download mismatch")
			}
			if err = files.Delete(ctx, key); err != nil {
				t.Fatal(err)
			}
			if fetched.Load() != 1 || signed.Load() != 5 {
				t.Fatalf("credential fetches=%d signed requests=%d", fetched.Load(), signed.Load())
			}
		})
	}
}

func TestGatewayUsesRolesAnywhereProcessAndExplicitProfile(t *testing.T) {
	isolateGatewayCredentials(t)
	dir := t.TempDir()
	processResponse := filepath.Join(dir, "credentials.json")
	response, _ := json.Marshal(map[string]any{"Version": 1, "AccessKeyId": "process-key", "SecretAccessKey": "process-secret", "SessionToken": "process-session", "Expiration": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	if err := os.WriteFile(processResponse, response, 0600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(dir, "config")
	if err := os.WriteFile(profile, []byte("[profile backend]\ncredential_process = cat "+processResponse+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", profile)
	t.Setenv("AWS_PROFILE", "backend")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=process-key/") || r.Header.Get("X-Amz-Security-Token") != "process-session" {
			t.Error("gateway did not use Roles Anywhere process session")
		}
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	files, _, err := NewGatewayFiles(ctx, config.ObjectStorageConf{Enabled: true, Provider: "s3", Bucket: "packages", Region: "us-east-1", Endpoint: server.URL, AccessKey: "legacy-key", SecretKey: "legacy-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = files.List(ctx, "test/codriver-gateway/", ""); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayCredentialFailureDoesNotFallBackToLegacyKeys(t *testing.T) {
	isolateGatewayCredentials(t)
	var objectCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/credentials" {
			objectCalls.Add(1)
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", server.URL+"/credentials")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	files, _, err := NewGatewayFiles(ctx, config.ObjectStorageConf{Enabled: true, Provider: "s3", Bucket: "packages", Region: "us-east-1", Endpoint: server.URL, AccessKey: "legacy-key", SecretKey: "legacy-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = files.List(ctx, "test/codriver-gateway/", ""); err == nil {
		t.Fatal("unavailable credentials should fail")
	}
	if objectCalls.Load() != 0 {
		t.Fatal("S3 was contacted using legacy keys despite unavailable role credentials")
	}
}

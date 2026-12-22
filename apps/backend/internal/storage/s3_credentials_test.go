package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func isolateAWSCredentials(t *testing.T) {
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

func TestS3UsesContainerCredentialsDespiteLegacyKeys(t *testing.T) {
	isolateAWSCredentials(t)
	var credentialsFetched atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/credentials" {
			credentialsFetched.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"AccessKeyId": "container-key", "SecretAccessKey": "container-secret",
				"Token": "container-session", "Expiration": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
			})
			return
		}
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=container-key/") || r.Header.Get("X-Amz-Security-Token") != "container-session" {
			t.Error("S3 request did not use container session credentials")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, "content")
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	defer server.Close()
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", server.URL+"/credentials")
	client, err := NewS3Client(S3Config{
		Bucket: "bucket", Region: "us-east-1", Endpoint: server.URL,
		AccessKey: "legacy-key", SecretKey: "legacy-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Put(ctx, PutObjectInput{Key: "file.txt", Body: []byte("content")}); err != nil {
		t.Fatal(err)
	}
	if body, err := client.Get(ctx, "file.txt"); err != nil || string(body) != "content" {
		t.Fatalf("download = %q, error = %v", body, err)
	}
	if err := client.Delete(ctx, "file.txt"); err != nil {
		t.Fatal(err)
	}
	checkSignedURL := func(raw string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(u.Query().Get("X-Amz-Credential"), "container-key/") || u.Query().Get("X-Amz-Security-Token") != "container-session" {
			t.Fatal("presigned URL did not use container session credentials")
		}
	}
	checkSignedURL(client.SignURL(ctx, "file.txt", 300))
	checkSignedURL(client.SignDownloadURL(ctx, "file.txt", 300, "attachment", "text/plain"))
	prepared, err := client.PresignPut(ctx, PresignPutInput{Key: "file.txt", SizeBytes: 7})
	checkSignedURL(prepared.URL, err)
	imageBed, err := NewImageBedClient(config.ImageBedConf{Endpoint: server.URL}, "bucket", "us-east-1", "legacy-image-key", "legacy-image-secret", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := imageBed.Put(ctx, ImageBedPutInput{FileName: "image.png", ContentType: "image/png", Body: []byte("content")}); err != nil {
		t.Fatal(err)
	}
	if credentialsFetched.Load() != 2 {
		t.Fatalf("credential endpoint calls = %d, want one per client", credentialsFetched.Load())
	}
}

func TestS3CredentialFailureDoesNotFallBackToLegacyKeys(t *testing.T) {
	isolateAWSCredentials(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", server.URL)
	client, err := NewS3Client(S3Config{Bucket: "bucket", Region: "us-east-1", AccessKey: "legacy-key", SecretKey: "legacy-secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := client.SignURL(ctx, "file", 300); err == nil {
		t.Fatal("presigning succeeded despite unavailable container credentials")
	}
}

func TestS3RolesAnywhereMountedProfile(t *testing.T) {
	for _, tc := range []struct {
		name, profile, key string
		explicit           bool
	}{
		{name: "mounted default", profile: "default", key: "mounted-role"},
		{name: "mounted named profile", profile: "profile backend", key: "mounted-role"},
		{name: "explicit config wins", profile: "default", key: "explicit-role", explicit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateAWSCredentials(t)
			t.Setenv("AWS_CONFIG_FILE", "")
			dir := t.TempDir()
			writeProfile := func(name, profile, key string) string {
				t.Helper()
				// Fake the external signing helper without contacting IAM or S3.
				body, err := json.Marshal(map[string]any{
					"Version": 1, "AccessKeyId": key, "SecretAccessKey": "test-secret",
					"SessionToken": "role-session", "Expiration": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
				})
				if err != nil {
					t.Fatal(err)
				}
				response := filepath.Join(dir, name+".json")
				if err := os.WriteFile(response, body, 0600); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, name+".config")
				content := "[" + profile + "]\ncredential_process = cat " + response + "\n"
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				return path
			}
			mounted := writeProfile("mounted", tc.profile, "mounted-role")
			if tc.profile != "default" {
				t.Setenv("AWS_PROFILE", "backend")
			}
			if tc.explicit {
				t.Setenv("AWS_CONFIG_FILE", writeProfile("explicit", "default", "explicit-role"))
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cfg, err := loadS3AWSConfig(ctx, "us-east-1", mounted)
			if err != nil {
				t.Fatal(err)
			}
			signer := s3.NewPresignClient(s3.NewFromConfig(cfg))
			signed, err := signer.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String("bucket"), Key: aws.String("file")})
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(signed.URL)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(u.Query().Get("X-Amz-Credential"), tc.key+"/") || u.Query().Get("X-Amz-Security-Token") != "role-session" {
				t.Fatal("presigned request did not use the expected process credentials")
			}
		})
	}
}

func TestS3MissingMountedProfileUsesDefaultCredentialChain(t *testing.T) {
	isolateAWSCredentials(t)
	t.Setenv("AWS_CONFIG_FILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "sdk-env-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "sdk-env-secret")
	cfg, err := loadS3AWSConfig(context.Background(), "us-east-1", filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatal(err)
	}
	creds, err := cfg.Credentials.Retrieve(context.Background())
	if err != nil || creds.AccessKeyID != "sdk-env-key" {
		t.Fatalf("default credential chain changed: %v", err)
	}
}

func TestS3UnreadableMountedProfileReturnsError(t *testing.T) {
	isolateAWSCredentials(t)
	t.Setenv("AWS_CONFIG_FILE", "")
	if _, err := loadS3AWSConfig(context.Background(), "us-east-1", t.TempDir()); err == nil {
		t.Fatal("a mounted directory was silently accepted as a profile file")
	}
}

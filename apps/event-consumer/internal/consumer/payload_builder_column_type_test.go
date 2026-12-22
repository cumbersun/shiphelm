package consumer

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/topology"
)

func TestConvertColumnValueStringArray(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  []string
	}{
		{name: "empty postgres uuid array", value: "{}", want: []string{}},
		{
			name:  "postgres uuid array",
			value: "{01f22e79-8c3e-4a2d-b79a-b28a0ae3c7e8,a25d91cc-ef28-4c05-9be3-31fac2b21274}",
			want: []string{
				"01f22e79-8c3e-4a2d-b79a-b28a0ae3c7e8",
				"a25d91cc-ef28-4c05-9be3-31fac2b21274",
			},
		},
		{name: "request json array", value: []any{"user-1", "user-2"}, want: []string{"user-1", "user-2"}},
		{name: "null database array", value: nil, want: []string{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := convertColumnValue(test.value, "stringArray")
			if err != nil {
				t.Fatalf("convertColumnValue() error = %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("convertColumnValue() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestConvertColumnValueNullableString(t *testing.T) {
	got, err := convertColumnValue(nil, "string")
	if err != nil {
		t.Fatalf("convertColumnValue() error = %v", err)
	}
	if got != "" {
		t.Fatalf("convertColumnValue() = %#v, want empty string", got)
	}
}

func TestBuildLookupObjectConvertsJSONAndKeepsRepositoryFields(t *testing.T) {
	createdAt := time.Unix(1786944531, 0).UTC()
	got, err := buildLookupObject(map[string]any{
		"id":          "repository-1",
		"repo_url":    "https://git.example.com/group/repo.git",
		"dev_tags":    []byte(`["FE","BE"]`),
		"created_at":  createdAt,
		"ignored_col": "ignored",
	}, []topology.SelectField{
		{Name: "id", From: "id"},
		{Name: "repoUrl", From: "repo_url"},
		{Name: "devTags", From: "dev_tags", Type: "json"},
		{Name: "createdAt", From: "created_at"},
	})
	if err != nil {
		t.Fatalf("buildLookupObject() error = %v", err)
	}
	want := map[string]any{
		"id":        "repository-1",
		"repoUrl":   "https://git.example.com/group/repo.git",
		"devTags":   []any{"FE", "BE"},
		"createdAt": createdAt,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildLookupObject() = %#v, want %#v", got, want)
	}
}

func TestNormalizePayloadValuesConvertsLookupObjectTimes(t *testing.T) {
	payload := map[string]any{
		"repositories": []map[string]any{{"createdAt": time.Unix(1786944531, 0).UTC()}},
	}
	normalizePayloadValues(payload)
	repositories := payload["repositories"].([]map[string]any)
	if repositories[0]["createdAt"] != int64(1786944531) {
		t.Fatalf("createdAt = %#v, want unix timestamp", repositories[0]["createdAt"])
	}
}

func TestBusinessRepositorySnapshotKeepsRepositories(t *testing.T) {
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}
	match := loaded.MatchRoute("POST", "/api/businesses/business-1/repositories")
	if match == nil {
		t.Fatal("business repository route is missing")
	}
	repositories := []map[string]any{{
		"id": "repository-1", "repoUrl": "https://git.example.com/group/repo.git", "devTags": []any{"FE"},
	}}
	payload := map[string]any{"id": "business-1", "repositories": repositories}

	ApplyFinalPayloadConfig(payload, match.ResourceCfg, match.RouteCfg)
	snapshot, ok := payload["snapshot"].(map[string]any)
	if !ok {
		t.Fatalf("snapshot = %#v, want object", payload["snapshot"])
	}
	if !reflect.DeepEqual(snapshot["repositories"], repositories) {
		t.Fatalf("snapshot repositories = %#v, want %#v", snapshot["repositories"], repositories)
	}
}

func TestRequirementCommentIncludesCanonicalTarget(t *testing.T) {
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}
	match := loaded.MatchRoute("POST", "/api/requirements/requirement-1/comments")
	if match == nil {
		t.Fatal("requirement comment route is not configured")
	}

	payload := map[string]any{
		"entityId":      "requirement-1",
		"requirementId": "requirement-1",
	}
	ApplyFinalPayloadConfig(payload, match.ResourceCfg, match.RouteCfg)
	if payload["targetExternalId"] != "requirement-1" {
		t.Fatalf("targetExternalId = %#v", payload["targetExternalId"])
	}
	if payload["ticketId"] != "requirement-1" {
		t.Fatalf("ticketId = %#v", payload["ticketId"])
	}
}

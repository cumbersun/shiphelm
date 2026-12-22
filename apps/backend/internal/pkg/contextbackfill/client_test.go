package contextbackfill

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientCreatesAndReadsBackfillJob(t *testing.T) {
	const jobID = "bf_0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer data-secret" {
			t.Fatalf("authorization=%q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/internal/admin/data/backfill-jobs":
			if r.Header.Get("Idempotency-Key") != "pre-mongo-live-1" {
				t.Fatalf("idempotency=%q", r.Header.Get("Idempotency-Key"))
			}
			if r.Header.Get("X-Requested-By") != "user-1" {
				t.Fatalf("requested-by=%q", r.Header.Get("X-Requested-By"))
			}
			var request CreateRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if request.Type != JobTypeMongoContextSearch || string(request.Options) != `{"collection":"all","dry_run":false}` {
				t.Fatalf("request=%+v options=%s", request, request.Options)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"` + jobID + `","type":"mongo-context-search","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/internal/admin/data/backfill-jobs/"+jobID:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + jobID + `","status":"succeeded"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/internal/admin/data/backfill-jobs":
			if r.URL.Query().Get("limit") != "15" {
				t.Fatalf("limit=%q", r.URL.Query().Get("limit"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"id":"` + jobID + `","status":"running","progress":{"processed":5}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "data-secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	created, err := client.CreateJob(context.Background(), CreateRequest{
		Type:    JobTypeMongoContextSearch,
		Options: json.RawMessage(`{"collection":"all","dry_run":false}`),
	}, "pre-mongo-live-1", "user-1")
	if err != nil || created.ID != jobID || created.Status != "queued" {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	job, err := client.GetJob(context.Background(), jobID)
	if err != nil || job.ID != jobID || job.Status != "succeeded" {
		t.Fatalf("job=%+v err=%v", job, err)
	}
	jobs, err := client.ListJobs(context.Background(), 15)
	if err != nil || len(jobs.Items) != 1 || jobs.Items[0].ID != jobID || jobs.Items[0].Status != "running" {
		t.Fatalf("jobs=%+v err=%v", jobs, err)
	}
}

func TestCreateRequestAcceptsEveryDataBackfillJobType(t *testing.T) {
	for _, jobType := range []JobType{JobTypeS3History, JobTypeS3Reconcile, JobTypeMongoContextSearch} {
		if err := (CreateRequest{Type: jobType, Options: json.RawMessage(`{"dry_run":true}`)}).Validate(); err != nil {
			t.Fatalf("jobType=%q err=%v", jobType, err)
		}
	}
}

func TestClientPreservesDataPlatformError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"idempotency_conflict","message":"key already used"}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "data-secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.CreateJob(context.Background(), CreateRequest{
		Type:    JobTypeS3History,
		Options: json.RawMessage(`{"source":"all","dry_run":false}`),
	}, "duplicate", "user-1")
	remote, ok := err.(*Error)
	if !ok || remote.Status != http.StatusConflict || remote.Code != "idempotency_conflict" || remote.Message != "key already used" {
		t.Fatalf("err=%T %+v", err, err)
	}
}

func TestClientManuallyConsumesContextDelivery(t *testing.T) {
	event := `{"event_id":"evt-1","ref":{"namespace_id":"default","object_type":"task_artifact","object_id":"artifact-1"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/dev/context/consume" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer manual-secret" {
			t.Fatalf("authorization=%q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Kafka-Key") != "manual-key" {
			t.Fatalf("headers=%v", r.Header)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != event {
			t.Fatalf("body=%q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"handled":true,"outcome":"created","stream":"manual","source_topic":"context-file","key":"manual-key","event_id":"evt-1","object_type":"task_artifact","object_id":"artifact-1"}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "manual-secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.ConsumeContext(context.Background(), strings.NewReader(event), "manual-key")
	if err != nil || !result.Handled || result.Outcome != "created" || result.EventID != "evt-1" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestClientManualConsumePreservesDataPlatformError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":"consumer_failed","message":"retry producer unavailable"}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "manual-secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ConsumeContext(context.Background(), strings.NewReader(`{"event_id":"evt-1"}`), "")
	remote, ok := err.(*Error)
	if !ok || remote.Status != http.StatusServiceUnavailable || remote.Code != "consumer_failed" || remote.Message != "retry producer unavailable" {
		t.Fatalf("err=%T %+v", err, err)
	}
}

func TestClientListsContextFileFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/internal/admin/data/context/file-failures" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer data-secret" {
			t.Fatalf("authorization=%q", r.Header.Get("Authorization"))
		}
		query := r.URL.Query()
		if strings.Join(query["status"], ",") != "FAILED,UNSUPPORTED" ||
			query.Get("source_type") != "task_artifact" || query.Get("source_id") != "artifact-1" ||
			query.Get("limit") != "200" || query.Get("offset") != "5" {
			t.Fatalf("query=%v", query)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"items":[{"namespace_id":"default","source_type":"task_artifact","source_id":"artifact-1","status":"FAILED","error_code":"FILE_PARSE_FAILED","parser_version":6,"normalizer_version":2,"tokenizer_version":2,"chunk_count":3,"active_chunk_count":0,"chunk_count_matches":false,"line_count":0,"updated_at":"2026-08-31T10:30:00Z"}],
			"limit":200,"offset":5,"total":118,"has_more":false
		}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "data-secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.ListFileFailures(context.Background(), FileFailureQuery{
		Statuses: []string{"FAILED", "UNSUPPORTED"}, SourceType: "task_artifact", SourceID: "artifact-1",
		Limit: 200, Offset: 5,
	})
	if err != nil || page.Total != 118 || len(page.Items) != 1 || page.Items[0].ErrorCode != "FILE_PARSE_FAILED" ||
		page.Items[0].ChunkCountMatches {
		t.Fatalf("page=%+v err=%v", page, err)
	}
}

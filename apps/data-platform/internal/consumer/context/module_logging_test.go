package contextconsumer

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

func TestContextProcessingLogsStableSuccessDiagnostics(t *testing.T) {
	var output bytes.Buffer
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	log.SetOutput(&output)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	})
	request := domain.ProcessRequest{
		EventID: "event-1", TraceID: "trace-1", RetryCount: 2,
		Ref: domain.ObjectRef{
			NamespaceID: "default", ObjectType: contextv1.ObjectTaskArtifact, ObjectID: "artifact-1",
		},
	}
	result := domain.ProcessResult{
		Outcome: domain.OutcomeUnchanged, ParseID: "parse-1", ChunksWritten: 5, Duration: 125 * time.Millisecond,
	}

	logContextProcessingResult(FileStreamName, request, result)

	got := output.String()
	for _, want := range []string{
		`Context file processed:`, `stream="context-file"`, `outcome="unchanged"`,
		`event_id="event-1"`, `object_type="task_artifact"`, `object_id="artifact-1"`,
		`parse_id="parse-1"`, `chunks_written=5`, `duration_ms=125`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("log %q does not contain %q", got, want)
		}
	}
}

func TestContextProcessingLogsStableFailureDiagnostics(t *testing.T) {
	var output bytes.Buffer
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	log.SetOutput(&output)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	})
	request := domain.ProcessRequest{
		EventID: "event-2", RetryCount: 3,
		Ref: domain.ObjectRef{
			NamespaceID: "default", ObjectType: contextv1.ObjectRequirementAsset, ObjectID: "asset-1",
		},
	}

	logContextProcessingFailure(RetryStreamName, request, failureDescription{
		Stage: string(domain.StageParse), Code: "FILE_PARSE_FAILED", Retryable: true,
	})

	got := output.String()
	for _, want := range []string{
		`Context file processing failed:`, `stream="context-retry"`, `event_id="event-2"`,
		`object_type="requirement_asset"`, `object_id="asset-1"`, `retry_count=3`,
		`stage="PARSE"`, `error_code="FILE_PARSE_FAILED"`, `retryable=true`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("log %q does not contain %q", got, want)
		}
	}
}

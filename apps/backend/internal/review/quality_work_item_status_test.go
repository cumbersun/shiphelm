package review

import (
	"strings"
	"testing"
)

func TestQualityReviewWorkItemStatusUpdateSQLCastsCompletedTimestamp(t *testing.T) {
	if !strings.Contains(QualityReviewWorkItemStatusUpdateSQL, "CAST(? AS timestamptz)") {
		t.Fatal("completed_at CASE timestamp must be explicitly cast to avoid PostgreSQL SQLSTATE 42804")
	}
}

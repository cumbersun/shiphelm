package logic

import (
	"encoding/json"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestIssueConfirmationReturnPreservesQCAndInvalidatesDownstream(t *testing.T) {
	row := &repo.FeedbackTicketRecord{
		FeedbackType: "issue", Stage: "pending_confirmation", CurrentStep: "ts_confirmation", Version: 12, CycleNo: 2, NodeAttempt: 7,
		NodeData:           repo.JSONBytes(`{"issueEvaluation":{"comment":"已确认 Bug"},"issueProcessing":{"rootCause":"已填写根因"},"confirmation":{"comment":"需要重新处理"}}`),
		NodeResultValidity: repo.JSONBytes(`{"issueEvaluation":{"submissionId":"qc","submittedVersion":8,"cycleNo":2,"nodeAttempt":5,"valid":true},"issueProcessing":{"submissionId":"processing","submittedVersion":10,"cycleNo":2,"nodeAttempt":6,"valid":true},"confirmation":{"submissionId":"confirmation","submittedVersion":11,"cycleNo":2,"nodeAttempt":7,"valid":true},"review":{"submissionId":"previous-review","submittedVersion":6,"cycleNo":1,"nodeAttempt":4,"valid":false}}`),
	}
	dataBefore := string(row.NodeData)
	if err := returnIssueToProcessing(row); err != nil {
		t.Fatal(err)
	}
	if row.Stage != "processing" || row.CurrentStep != "issue_evaluation" || row.NodeAttempt != 8 || row.CycleNo != 2 || row.Version != 12 || string(row.NodeData) != dataBefore {
		t.Fatalf("return lost fields, changed round/version or used wrong step: %+v", row)
	}
	var validity map[string]map[string]any
	if err := json.Unmarshal(row.NodeResultValidity, &validity); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(validity["issueEvaluation"], map[string]any{"submissionId": "qc", "submittedVersion": float64(8), "cycleNo": float64(2), "nodeAttempt": float64(5), "valid": false}) {
		t.Fatalf("QC snapshot pointer changed: %+v", validity["issueEvaluation"])
	}
	for _, key := range []string{"issueEvaluation", "issueProcessing", "confirmation", "review"} {
		if validity[key]["valid"] != false || validity[key]["submissionId"] == "" {
			t.Fatalf("downstream result was not retained as invalid: %s %+v", key, validity[key])
		}
	}
}

func TestIssueReturnRejectsOtherNodesAndMalformedValidityWithoutChangingTicket(t *testing.T) {
	for _, test := range []struct {
		name, feedbackType, stage, step, validity string
		suspended                                 bool
	}{
		{"suggestion needs its own rules", "suggestion", "pending_confirmation", "ts_confirmation", "{}", false},
		{"already processing", "issue", "processing", "issue_processing", "{}", false},
		{"review is another return action", "issue", "pending_review", "ts_review", "{}", false},
		{"wrong internal step", "issue", "pending_confirmation", "issue_processing", "{}", false},
		{"suspended confirmation must resume", "issue", "pending_confirmation", "ts_confirmation", "{}", true},
		{"broken validity JSON", "issue", "pending_confirmation", "ts_confirmation", "{", false},
		{"unknown validity fields", "issue", "pending_confirmation", "ts_confirmation", `{"issueEvaluation":{"valid":true,"unexpected":1}}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := repo.FeedbackTicketRecord{FeedbackType: test.feedbackType, Stage: test.stage, CurrentStep: test.step, IsSuspended: test.suspended, NodeResultValidity: repo.JSONBytes(test.validity), NodeAttempt: 7, CycleNo: 2, Version: 12}
			before := row
			if err := returnIssueToProcessing(&row); err == nil {
				t.Fatal("invalid return succeeded")
			}
			if !reflect.DeepEqual(row, before) {
				t.Fatalf("failed return modified ticket: %+v", row)
			}
		})
	}
}

package logic

import (
 "encoding/json"
 "testing"
 "gateai_aicp/apps/backend/internal/repo"
)
func TestFeedbackPRDClearsHiddenAssessmentFields(t *testing.T) {
 for _, tc:=range []struct{kind,step,old,patch,key string}{
 {"suggestion","suggestion_evaluation",`{"suggestionEvaluation":{"conclusion":"有效建议","suggestionType":"交互优化","priority":"P1","complexity":"L2"}}`,`{"suggestionEvaluation":{"conclusion":"无效建议"}}`,"suggestionType"},
 {"issue","issue_evaluation",`{"issueEvaluation":{"engineeringConclusion":"确认 Bug","issueType":"代码类问题"}}`,`{"issueEvaluation":{"engineeringConclusion":"非 Bug"}}`,"issueType"},
 } {t.Run(tc.kind,func(t *testing.T){
 row:=workflowRow(tc.kind,"processing",tc.step);row.NodeData=repo.JSONBytes(tc.old)
 if err:=applyFeedbackDraft(row,FeedbackDraftRequest{NodeData:json.RawMessage(tc.patch)});err!=nil{t.Fatal(err)}
 var modules map[string]map[string]any;json.Unmarshal(row.NodeData,&modules)
 for _, data:=range modules {if value,exists:=data[tc.key];exists&&value!=nil&&value!=""{t.Fatal("hidden field retained",data)}}
 })}
}

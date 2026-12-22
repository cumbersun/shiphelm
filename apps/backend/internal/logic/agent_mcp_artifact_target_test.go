package logic

import (
 "encoding/json"
 "testing"
)
func TestV2ArtifactUploadBindingsAreTypedAndLegacyCompatible(t *testing.T) {
 old:=`{"agent_artifact_upload":{"work_item_id":"wi","requirement_id":"req","requirement_node_id":"node"}}`
 b,ok:=parseAgentArtifactUploadBinding(old);if !ok{t.Fatal("legacy upload lost")}
 if b.TargetType!="work_item"||b.TargetID!="wi"{t.Fatal("legacy target not normalized",b)}
 for _,kind:=range []string{"mission","bug","project"} {
  raw,_:=json.Marshal(map[string]any{"agent_artifact_upload":agentArtifactUploadBinding{Version:2,TargetType:kind,TargetID:"owner",SpaceID:"space"}})
  got,ok:=parseAgentArtifactUploadBinding(string(raw));if !ok||got.TargetType!=kind||got.TargetID!="owner"{t.Fatalf("%s binding rejected",kind)}
 }
 for _,raw:=range []string{`{"agent_artifact_upload":{"version":2,"target_type":"task","target_id":"x","space_id":"space"}}`,`{"agent_artifact_upload":{"version":2,"target_type":"mission","target_id":""}}`} {
  if _,ok:=parseAgentArtifactUploadBinding(raw);ok{t.Fatal("invalid owner binding accepted")}
 }
}

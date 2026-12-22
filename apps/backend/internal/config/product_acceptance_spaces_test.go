package config

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestProductAcceptanceSpaceScopeSnapshot(t *testing.T) {
	const id = "82bc37e3-5f27-43aa-9b42-834bc46c3501"
	var input ProductAcceptanceReviewConf
	if err := json.Unmarshal([]byte(`{"SpaceIDs":[" 82BC37E3-5F27-43AA-9B42-834BC46C3501 ","82bc37e3-5f27-43aa-9b42-834bc46c3501"]}`), &input); err != nil {
		t.Fatal(err)
	}
	snapshot, err := input.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(snapshot)
	var saved map[string]any
	json.Unmarshal(body, &saved)
	if !reflect.DeepEqual(saved["SpaceIDs"], []any{id}) {
		t.Fatalf("space scope discarded or not normalized: %s", body)
	}
	for _, raw := range []string{`{"SpaceIDs":[""]}`, `{"SpaceIDs":["invalid"]}`, `{"SpaceIDs":["00000000-0000-0000-0000-000000000000"]}`} {
		var invalid ProductAcceptanceReviewConf
		json.Unmarshal([]byte(raw), &invalid)
		if _, err := invalid.Snapshot(); err == nil {
			t.Fatalf("invalid scope accepted: %s", raw)
		}
	}
	before := input.SpaceIDs[0]
	snapshot.SpaceIDs[0] = "changed"
	if input.SpaceIDs[0] != before {
		t.Fatal("scope snapshot shares mutable slice with live config")
	}
	var another ProductAcceptanceReviewConf
	json.Unmarshal([]byte(`{"SpaceIDs":["11111111-1111-4111-8111-111111111111"]}`), &another)
	one, _ := input.Fingerprint()
	two, _ := another.Fingerprint()
	if one == two {
		t.Fatal("space changes must change timer configuration fingerprint")
	}
}

func TestProductAcceptanceSpaceScopeLoadsFromNacosYAML(t *testing.T) {
	var cfg Config
	if err := conf.LoadFromYamlBytes([]byte(`Name: test
Host: 127.0.0.1
Port: 8080
Inner:
  Name: test-inner
  Host: 127.0.0.1
  Port: 8081
ProductAcceptanceReview:
  SpaceIDs:
    - 82bc37e3-5f27-43aa-9b42-834bc46c3501
`), &cfg); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(cfg.ProductAcceptanceReview)
	var saved map[string]any
	json.Unmarshal(body, &saved)
	if !reflect.DeepEqual(saved["SpaceIDs"], []any{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}) {
		t.Fatalf("Nacos scope lost: %s", body)
	}
}

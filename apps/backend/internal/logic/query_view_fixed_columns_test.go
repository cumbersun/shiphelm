package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryviews"
	"testing"
)

func TestViewFixedColumnsCompatibility(t *testing.T) {
	empty := []string{}
	pins := []string{"status", "missing", "title", "status"}
	for _, tc := range []struct {
		name string
		pins *[]string
		want string
	}{
		{"legacy", nil, "null"}, {"unpin all", &empty, "[]"}, {"valid visible order", &pins, `["title","status"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := encodeViewFixedLeft(tc.pins, []string{"title", "status"})
			if raw != tc.want {
				t.Fatalf("got %s want %s", raw, tc.want)
			}
			got, _ := json.Marshal(decodeViewFixedLeft(raw))
			if string(got) != tc.want {
				t.Fatalf("round trip: %s", got)
			}
		})
	}
}

func TestFixedColumnsRequestAndResponsePreserveEmpty(t *testing.T) {
	var request PatchQueryViewRequest
	if err := json.Unmarshal([]byte(`{"fixedLeft":[]}`), &request); err != nil {
		t.Fatal(err)
	}
	if request.FixedLeft == nil || len(*request.FixedLeft) != 0 {
		t.Fatal("explicit empty must be distinguishable from omission")
	}
	raw, _ := json.Marshal(QueryViewEntity{FixedLeft: request.FixedLeft})
	var object map[string]json.RawMessage
	_ = json.Unmarshal(raw, &object)
	if string(object["fixedLeft"]) != "[]" {
		t.Fatalf("empty dropped: %s", raw)
	}
}

func TestManagedFixedColumnsCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, raw  string
		management []string
		explicit   *[]string
		want       string
	}{
		{"legacy preserves default", "null", nil, nil, "null"},
		{"management client", "null", []string{"status", "missing"}, nil, `["status"]`},
		{"explicit empty wins", `["title"]`, []string{"status"}, new([]string), `[]`},
		{"management update wins existing", `["title"]`, []string{"status"}, nil, `["status"]`},
		{"column change keeps pins", `["status"]`, nil, nil, `["status"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := &queryviews.Settings{FixedLeft: tc.management}
			got := resolveManagedFixedLeft(tc.explicit, settings, tc.raw, []string{"title", "status"})
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

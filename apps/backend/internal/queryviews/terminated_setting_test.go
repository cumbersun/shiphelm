package queryviews

import (
	"encoding/json"
	"testing"
)

func TestSettingsPreserveShowTerminated(t *testing.T) {
	for _, value := range []string{"true", "false"} {
		var settings Settings
		if err := json.Unmarshal([]byte(`{"showTerminated":`+value+`}`), &settings); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if string(result["showTerminated"]) != value {
			t.Fatalf("showTerminated lost after settings round-trip: %s", data)
		}
	}
}

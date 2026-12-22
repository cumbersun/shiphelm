package types

import (
	"encoding/json"
	"testing"
)

func TestFeedbackSitesJSONContract(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`["主站","日本站"]`, `["主站","日本站"]`},
		{`"主站"`, `["主站"]`},
		{`"历史站点"`, `["历史站点"]`},
		{`""`, `[]`},
		{`null`, `[]`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			var attributes FeedbackAttributes
			if err := json.Unmarshal([]byte(`{"site":`+tc.input+`}`), &attributes); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(attributes.Site)
			if err != nil || string(encoded) != tc.want {
				t.Fatalf("got %s, %v; want %s", encoded, err, tc.want)
			}
		})
	}
}

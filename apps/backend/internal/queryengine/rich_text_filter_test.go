package queryengine

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"html"
	"strings"
	"testing"
)

func TestRichTextEntitiesAndParameterBinding(t *testing.T) {
	var entities map[string]string
	if err := json.Unmarshal([]byte(richTextEntities), &entities); err != nil {
		t.Fatal(err)
	}
	if len(entities) < 2000 {
		t.Fatal("incomplete named character reference table")
	}
	verified := 0
	for name, text := range entities {
		decoded := html.UnescapeString(name)
		if strings.HasPrefix(name, "&") && decoded != name {
			verified++
			if decoded != text {
				t.Fatalf("entity %s differs from HTML decoder", name)
			}
		}
	}
	if verified < 2000 {
		t.Fatal("too few independent entity checks")
	}
	for _, op := range []operator.OperatorType{operator.OpContains, operator.OpNotContains, operator.OpIsEmpty, operator.OpIsNotEmpty} {
		var value any
		if op == operator.OpContains || op == operator.OpNotContains {
			value = "O'Reilly"
		}
		sql, args, err := (RichTextResolver{Expression: "r.description"}).BuildFilterSQL(ResolveContext{}, op, value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(sql, "?") != len(args) {
			t.Fatal("literal regex questions interfere with positional driver binding")
		}
		if strings.Contains(sql, "O'Reilly") {
			t.Fatal("query value interpolated into SQL")
		}
	}
}

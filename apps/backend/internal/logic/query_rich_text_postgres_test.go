package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"reflect"
	"testing"
)

func TestQueryRichTextPostgres(t *testing.T) {
	tx := relatedLinksTestTx(t).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	for _, table := range []string{"requirements", "bugs"} {
		if err := tx.Exec("CREATE TEMP TABLE " + table + " (id text, description text, deleted_at timestamptz) ON COMMIT DROP").Error; err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		id      string
		html    any
		empty   bool
		matches bool
	}
	rows := []row{
		{"a-null", nil, true, false}, {"b-empty", "", true, false}, {"c-space", " \n\t", true, false},
		{"d-paragraph", "<p><br></p>", true, false}, {"e-entities", "<p>&nbsp;&#160;&#x200B;&ZeroWidthSpace;</p>", true, false},
		{"f-comment", "<!-- 理财 <img src='x'> -->", true, false}, {"g-hidden", "<script>理财 <img src='x'></script><style>理财</style><template>理财</template>", true, false},
		{"h-attribute", `<p title="理财 >" data-x='>理财'>其他正文</p>`, false, false},
		{"i-inline", "<p>理<strong>财</strong></p>", false, true}, {"j-numeric", "<p>&#29702;&#x8D22;</p>", false, true},
		{"k-block", "<p>理</p><p>财</p>", false, false}, {"l-image", `<p><img src="理财.png" alt="理财"></p>`, false, false},
		{"m-video", `<video src="movie.mp4"></video>`, false, false}, {"n-file", `<a data-w-e-type="attachment" href="file.pdf"></a>`, false, false},
		{"o-fake-media", `<span title="<img src='x'>"></span>`, true, false}, {"p-link", `<a href="理财.pdf"></a>`, true, false},
		{"q-escaped", "<p>&lt;img&gt; 理财 &amp; A&nbsp;B &copy; &NotEqualTilde;</p>", false, true},
		{"r-plain", "1 < 2 and 3 > 1", false, false}, {"s-quotes", "<p>O'Reilly</p>", false, false},
		{"t-controls", "<p>&#0;&#xD800;&#9999999999999999999;&#128;</p>", false, false},
		{"u-scripts", "<script>a</script>理财<script>b</script>", false, true},
	}
	for _, table := range []string{"requirements", "bugs"} {
		for _, r := range rows {
			if err := tx.Exec("INSERT INTO "+table+" VALUES (?, ?, NULL)", r.id, r.html).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, entity := range []string{"requirement", "bug"} {
		resource, err := getQueryResource(entity)
		if err != nil {
			t.Fatal(err)
		}
		query := func(node QueryFilterNode) []string {
			t.Helper()
			where, args, err := l.buildFilterSQL(&node, newQueryBuildState(resource))
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			if err := tx.Raw("SELECT "+resource.Alias+".id FROM "+resource.Table+" "+resource.Alias+" WHERE "+where+" ORDER BY "+resource.Alias+".id", args...).Scan(&ids).Error; err != nil {
				t.Fatalf("%s/%s SQL: %v", entity, node.Operator, err)
			}
			return ids
		}
		for _, op := range []string{"contains", "not_contains", "is_empty", "is_not_empty"} {
			var value any
			if op == "contains" || op == "not_contains" {
				value = "理财"
			}
			var expected []string
			for _, row := range rows {
				matches := row.matches
				switch op {
				case "not_contains":
					matches = row.html != nil && !row.matches
				case "is_empty":
					matches = row.empty
				case "is_not_empty":
					matches = !row.empty
				}
				if matches {
					expected = append(expected, row.id)
				}
			}
			node := QueryFilterNode{Field: "description", Operator: op, Value: value}
			if actual := query(node); !reflect.DeepEqual(actual, expected) {
				t.Fatalf("%s/%s got %v want %v", entity, op, actual, expected)
			}
			raw, _ := json.Marshal(node)
			var reopened QueryFilterNode
			_ = json.Unmarshal(raw, &reopened)
			if actual := query(reopened); !reflect.DeepEqual(actual, expected) {
				t.Fatal("roundtrip changed results")
			}
		}
		for _, c := range []struct{ keyword, id string }{{"©", "q-escaped"}, {"≂̸", "q-escaped"}, {"<img>", "q-escaped"}, {"A B", "q-escaped"}, {"O'Reilly", "s-quotes"}, {"€", "t-controls"}} {
			if got := query(QueryFilterNode{Field: "description", Operator: "contains", Value: c.keyword}); !reflect.DeepEqual(got, []string{c.id}) {
				t.Fatalf("%s keyword %q got %v", entity, c.keyword, got)
			}
		}
		// Count and pagination must use the normalized SQL predicate.
		where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: "description", Operator: "contains", Value: "理财"}, newQueryBuildState(resource))
		if err != nil {
			t.Fatal(err)
		}
		var total int64
		if err = tx.Raw("SELECT COUNT(*) FROM "+resource.Table+" "+resource.Alias+" WHERE "+where, args...).Scan(&total).Error; err != nil || total != 4 {
			t.Fatalf("count %d err %v", total, err)
		}
		var page []string
		if err = tx.Raw("SELECT "+resource.Alias+".id FROM "+resource.Table+" "+resource.Alias+" WHERE "+where+" ORDER BY "+resource.Alias+".id LIMIT 2 OFFSET 1", args...).Scan(&page).Error; err != nil || !reflect.DeepEqual(page, []string{"j-numeric", "q-escaped"}) {
			t.Fatalf("page %v err %v", page, err)
		}
	}
	resource, _ := getQueryResource("bug")
	where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: "description", Operator: "equals", Value: "<p>O'Reilly</p>"}, newQueryBuildState(resource))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := tx.Raw("SELECT b.id FROM bugs b WHERE "+where, args...).Scan(&ids).Error; err != nil || !reflect.DeepEqual(ids, []string{"s-quotes"}) {
		t.Fatalf("legacy HTML equality: %v %v", ids, err)
	}
}

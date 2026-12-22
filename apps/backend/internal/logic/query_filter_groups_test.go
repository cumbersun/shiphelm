package logic

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQueryFilterGroupsContract(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	r, _ := getQueryResource("mission")
	var filter QueryFilterNode
	raw := `{"logic":"OR","children":[{"logic":"AND","children":[{"field":"status","operator":"equals","value":"open"},{"field":"priority","operator":"equals","value":"P1"}]},{"logic":"AND","children":[{"field":"status","operator":"equals","value":"closed"},{"field":"priority","operator":"equals","value":"P2"}]}]}`
	if err := json.Unmarshal([]byte(raw), &filter); err != nil {
		t.Fatal(err)
	}
	sql, args, err := l.buildFilterSQL(&filter, newQueryBuildState(r))
	if err != nil || !strings.Contains(sql, " OR ") || strings.Count(sql, " AND ") != 2 || !reflect.DeepEqual(args, []any{"open", "P1", "closed", "P2"}) {
		t.Fatalf("%s %v %v", sql, args, err)
	}
	encoded, err := json.Marshal(filter)
	if err != nil {
		t.Fatal(err)
	}
	var reopened QueryFilterNode
	if err = json.Unmarshal(encoded, &reopened); err != nil {
		t.Fatal(err)
	}
	roundtripSQL, roundtripArgs, err := l.buildFilterSQL(&reopened, newQueryBuildState(r))
	if err != nil || roundtripSQL != sql || !reflect.DeepEqual(roundtripArgs, args) {
		t.Fatalf("round trip changed query: %s %v %v", roundtripSQL, roundtripArgs, err)
	}
	bad := filter
	bad.Children = append([]QueryFilterNode{}, filter.Children...)
	bad.Children[1].Logic = "XOR"
	if _, _, err = l.buildFilterSQL(&bad, newQueryBuildState(r)); err == nil {
		t.Fatal("accepted invalid child logic")
	}
	// Existing scope builders insert neutral empty groups; retain that API contract.
	empty := QueryFilterNode{Logic: "AND"}
	for _, node := range []*QueryFilterNode{nil, &empty, {Logic: "OR", Children: []QueryFilterNode{empty}}} {
		sql, args, err := l.buildFilterSQL(node, newQueryBuildState(r))
		if err != nil || sql != "" || len(args) != 0 {
			t.Fatalf("empty group: %s %v %v", sql, args, err)
		}
	}
	deep := QueryFilterNode{Field: "priority", Operator: "equals", Value: "P1"}
	for i := 0; i < 32; i++ {
		deep = QueryFilterNode{Logic: "AND", Children: []QueryFilterNode{deep}}
	}
	if _, _, err = l.buildFilterSQL(&deep, newQueryBuildState(r)); err != nil {
		t.Fatal(err)
	}
}

func TestQueryFilterGroupsPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	if err = db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err = tx.Exec(`CREATE TEMP TABLE missions(id text,status text,priority text) ON COMMIT DROP;
    INSERT INTO missions VALUES ('a','open','P1'),('b','open','P2'),('c','closed','P1'),('d','closed','P2'),('e','open',NULL),('f',NULL,'P2'),('g',NULL,'P1'),('h','closed',NULL);`).Error; err != nil {
		t.Fatal(err)
	}
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	r, _ := getQueryResource("mission")
	leaf := func(field, value string) QueryFilterNode {
		return QueryFilterNode{Field: field, Operator: "equals", Value: value}
	}
	for _, target := range []struct{ name, root, branch, want string }{
		{"OR of AND", "OR", "AND", "a,d"},
		{"AND of OR", "AND", "OR", "b,c"},
	} {
		t.Run(target.name, func(t *testing.T) {
			node := QueryFilterNode{Logic: target.root, Children: []QueryFilterNode{
				{Logic: target.branch, Children: []QueryFilterNode{leaf("status", "open"), leaf("priority", "P1")}},
				{Logic: target.branch, Children: []QueryFilterNode{leaf("status", "closed"), leaf("priority", "P2")}},
			}}
			where, args, err := l.buildFilterSQL(&node, newQueryBuildState(r))
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			if err = tx.Raw("SELECT m.id FROM missions m WHERE "+where+" ORDER BY m.id", args...).Scan(&ids).Error; err != nil {
				t.Fatal(err)
			}
			if strings.Join(ids, ",") != target.want {
				t.Fatalf("got %v want %s; %s", ids, target.want, where)
			}
		})
	}
}

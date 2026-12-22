package queryengine

import (
	"fmt"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestTextArrayResolverGroupsByElementWithoutSortingByStoredOrder(t *testing.T) {
	resolver := TextArrayResolver{
		Column:     "info_review_sites",
		TokenAlias: "site_token",
		SortCodes:  []string{"MAIN", "AU", "NONE"},
	}
	resolved, err := resolver.Resolve(ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Expression != "site_token.token" {
		t.Fatalf("expression = %q", resolved.Expression)
	}
	if len(resolved.Joins) != 1 || resolved.Joins[0].Type != "LEFT" || resolved.Joins[0].Alias != "site_token" {
		t.Fatalf("joins = %+v", resolved.Joins)
	}
	joinSQL := resolved.Joins[0].Table
	if !strings.Contains(joinSQL, "unnest") || !strings.Contains(joinSQL, "r.info_review_sites") {
		t.Fatalf("group join = %s", joinSQL)
	}
	if !strings.Contains(resolved.SortExpression, "WHEN 'MAIN' THEN '0'") || !strings.Contains(resolved.SortExpression, "WHEN 'AU' THEN '1'") {
		t.Fatalf("sort expression = %s", resolved.SortExpression)
	}
	if strings.Contains(resolved.SortExpression, "JOIN") {
		t.Fatalf("sort must stay a scalar expression: %s", resolved.SortExpression)
	}
}

func TestTextArraySortKeyUsesEnumRankNotCodeText(t *testing.T) {
	codes := []string{"MAIN", "AU", "TR", "UK", "BS", "BR", "AE", "JP", "EU", "MG", "VN", "NONE"}
	resolver := TextArrayResolver{Column: "info_review_sites", SortCodes: codes}
	resolved, err := resolver.Resolve(ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	sql := resolved.SortExpression
	if strings.Contains(sql, "string_agg(u.x,") {
		t.Fatalf("sort aggregates site codes, so AU sorts before MAIN: %s", sql)
	}
	if strings.Contains(sql, "COALESCE(string_agg") {
		t.Fatalf("empty sites become '' and sort first; they must stay NULL: %s", sql)
	}
	prev := ""
	for _, code := range codes {
		token := enumRankToken(t, sql, code)
		if prev != "" && token <= prev {
			t.Fatalf("rank %s (%s) is not after %s", code, token, prev)
		}
		if len(token) != len(enumRankToken(t, sql, codes[0])) {
			t.Fatalf("rank width differs: %s=%s", code, token)
		}
		prev = token
	}
	last := enumRankToken(t, sql, codes[len(codes)-1])
	if !strings.Contains(sql, fmt.Sprintf("ELSE '%s:' || u.x", nextRank(last))) {
		t.Fatalf("unknown codes must sort after %s: %s", last, sql)
	}
}

func enumRankToken(t *testing.T, sql, code string) string {
	t.Helper()
	marker := fmt.Sprintf("WHEN '%s' THEN '", code)
	i := strings.Index(sql, marker)
	if i < 0 {
		t.Fatalf("missing quoted rank for %s in %s", code, sql)
	}
	rest := sql[i+len(marker):]
	end := strings.Index(rest, "'")
	if end <= 0 {
		t.Fatalf("rank for %s is not a fixed token: %s", code, sql)
	}
	return rest[:end]
}

func nextRank(token string) string {
	n := 0
	for _, c := range token {
		n = n*10 + int(c-'0')
	}
	return fmt.Sprintf("%0*d", len(token), n+1)
}

func TestTextArrayResolverFilterUsesElementMembership(t *testing.T) {
	resolver := TextArrayResolver{Column: "info_review_sites", TokenAlias: "site_token"}
	ctx := ResolveContext{ResourceAlias: "r"}

	eq, args, err := resolver.BuildFilterSQL(ctx, operator.OpEquals, "AU")
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 1 || args[0] != "AU" || !strings.Contains(eq, "EXISTS") || !strings.Contains(eq, "r.info_review_sites") {
		t.Fatalf("equals sql=%s args=%v", eq, args)
	}
	if strings.Contains(eq, "JOIN") {
		t.Fatalf("filter must not join: %s", eq)
	}

	neq, _, err := resolver.BuildFilterSQL(ctx, operator.OpNotEquals, "AU")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(neq, "NOT EXISTS") {
		t.Fatalf("not_equals sql=%s", neq)
	}

	inSQL, inArgs, err := resolver.BuildFilterSQL(ctx, operator.OpIn, []any{"MAIN", "AU"})
	if err != nil {
		t.Fatal(err)
	}
	if len(inArgs) != 2 || !strings.Contains(inSQL, "IN (?, ?)") {
		t.Fatalf("in sql=%s args=%v", inSQL, inArgs)
	}

	emptySQL, emptyArgs, err := resolver.BuildFilterSQL(ctx, operator.OpIsEmpty, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyArgs) != 0 || !strings.Contains(emptySQL, "cardinality") || !strings.Contains(emptySQL, "IS NULL") {
		t.Fatalf("is_empty sql=%s args=%v", emptySQL, emptyArgs)
	}

	notEmptySQL, _, err := resolver.BuildFilterSQL(ctx, operator.OpIsNotEmpty, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notEmptySQL, "cardinality") || strings.Contains(notEmptySQL, "IS NULL OR") {
		t.Fatalf("is_not_empty sql=%s", notEmptySQL)
	}
}

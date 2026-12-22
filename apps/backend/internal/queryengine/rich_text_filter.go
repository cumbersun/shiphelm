package queryengine

import (
	_ "embed"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

//go:generate python3 generate_rich_text_entities.py

// WHATWG named character references, generated from Python html.entities.html5.
// Semicolon-terminated references are canonical in HTML emitted by our editor.
// Numeric HTML replacement rules (#0 and legacy control references) share this map.
//
//go:embed rich_text_entities.json
var richTextEntities string

// RichTextResolver keeps raw HTML for display; only filter predicates use readable text.
// All normalization remains in SQL, before pagination, grouping and permission-scoped results.
type RichTextResolver struct{ Expression string }

func (r RichTextResolver) Resolve(ResolveContext) (*ResolvedField, error) {
	return &ResolvedField{Expression: r.Expression}, nil
}

func (r RichTextResolver) BuildFilterSQL(_ ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	// Preserve existing BUG whole-HTML equality predicates without exposing them for new filters.
	if op == operator.OpEquals || op == operator.OpNotEquals {
		builder, _ := operator.GetOperator(op)
		return builder.Build(r.Expression, value)
	}
	predicate := ""
	args := []any{richTextEntities}
	switch op {
	case operator.OpContains, operator.OpNotContains:
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", nil, fmt.Errorf("rich text filter requires non-empty text")
		}
		predicate = "rt_result.text ILIKE ?"
		if op == operator.OpNotContains {
			predicate = "rt_result.text NOT ILIKE ?"
		}
		args = append(args, "%"+text+"%")
	case operator.OpIsEmpty, operator.OpIsNotEmpty:
		if value != nil {
			return "", nil, fmt.Errorf("rich text empty checks do not accept a value")
		}
		predicate = "(COALESCE(rt_result.text, '') = '' AND NOT rt_result.has_media)"
		if op == operator.OpIsNotEmpty {
			predicate = "NOT " + predicate
		}
	default:
		return "", nil, fmt.Errorf("unsupported rich text operator %s", op)
	}
	return "(" + richTextFilterProjection(r.Expression) + " SELECT " + predicate + " FROM rt_result)", args, nil
}

func richTextFilterProjection(expression string) string {
	// Quote-aware HTML tags keep '>' inside attributes from leaking into searchable text.
	const attributeBody = `(?:[^>"']|"[^"]*"|'[^']*')*`
	tag := `<(?:/?[A-Za-z][A-Za-z0-9:_-]*|!)` + attributeBody + `>`
	markup := `regexp_replace(COALESCE(rt_source.raw, ''), $rt$<!--.*?-->$rt$, '', 'gs')`
	for _, hidden := range []string{"script", "style", "template", "head"} {
		markup = fmt.Sprintf("regexp_replace(%s, $rt$<%s\\M%s>([^<]|<(?!/%s[[:space:]]*>))*</%s[[:space:]]*>$rt$, '', 'gis')", markup, hidden, attributeBody, hidden, hidden)
	}
	blocks := `</?(?:p|div|li|ul|ol|table|thead|tbody|tr|td|th|blockquote|pre|h[1-6]|br|hr)\M` + attributeBody + `>`
	visible := fmt.Sprintf("regexp_replace(regexp_replace(rt_markup.markup, $rt$%s$rt$, ' ', 'gi'), $rt$%s$rt$, '', 'g')", blocks, tag)
	media := fmt.Sprintf(`EXISTS (SELECT 1 FROM regexp_matches(rt_visible.markup, $rt$(%s)$rt$, 'g') AS rt_tag(parts)
        WHERE rt_tag.parts[1] ~* $rt$^<(img|video|audio|iframe|object|embed|svg|canvas)\M$rt$
        OR rt_tag.parts[1] ~* $rt$^<[^>]*[[:space:]]data-w-e-type[[:space:]]*=[[:space:]]*["']attachment["']$rt$)`, tag)
	// Decode after stripping tags: escaped '<img>' is text, never media or markup.
	decoded := `(SELECT string_agg(CASE
        WHEN rt_codes.token ~ '^&#' THEN
            CASE WHEN rt_codes.code IS NULL OR rt_codes.code > 1114111 OR rt_codes.code BETWEEN 55296 AND 57343 THEN chr(65533)
                 ELSE COALESCE(rt_entities.mapping ->> ('#' || rt_codes.code::text), chr(rt_codes.code)) END
        ELSE COALESCE(rt_entities.mapping ->> rt_codes.token, rt_codes.token) END, '' ORDER BY rt_codes.ordinality)
        FROM (SELECT rt_token.parts[1] AS token, rt_token.ordinality,
            CASE WHEN rt_token.parts[1] ~ '^&#[0-9]{1,7};$' THEN substring(rt_token.parts[1] FROM 3 FOR length(rt_token.parts[1])-3)::int
                 WHEN rt_token.parts[1] ~ '^&#[xX][0-9a-fA-F]{1,6};$' THEN ('x'||lpad(substring(rt_token.parts[1] FROM 4 FOR length(rt_token.parts[1])-4),8,'0'))::bit(32)::int END AS code
            FROM regexp_matches(rt_visible.visible, $rt$(&#[xX][0-9a-fA-F]+;|&#[0-9]+;|&[A-Za-z][A-Za-z0-9]+;|[^&]+|&)$rt$, 'g') WITH ORDINALITY AS rt_token(parts,ordinality)) rt_codes)`
	// NBSP, zero-width editor fillers and Unicode spaces do not make an empty paragraph nonempty.
	whitespace := `[[:space:]` + "\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u200b\u2028\u2029\u202f\u205f\u2060\u3000\ufeff" + `]`
	projection := fmt.Sprintf(`WITH rt_source AS (SELECT %s AS raw), rt_entities AS (SELECT ?::jsonb AS mapping),
        rt_markup AS (SELECT raw, %s AS markup FROM rt_source),
        rt_visible AS (SELECT raw, markup, %s AS visible FROM rt_markup),
        rt_result AS (SELECT CASE WHEN rt_visible.raw IS NULL THEN NULL ELSE btrim(regexp_replace(COALESCE(%s,''), $rt$%s+$rt$, ' ', 'g')) END AS text,
            %s AS has_media FROM rt_visible CROSS JOIN rt_entities)`, expression, markup, visible, decoded, whitespace, media)
	// GORM's positional binder also sees question marks inside SQL string literals.
	// Keep regex quantifiers/noncapturing groups as chr(63), not bind placeholders.
	parts := strings.Split(projection, "$rt$")
	for i := 1; i < len(parts); i += 2 {
		parts[i] = strings.ReplaceAll(parts[i], "?", "$rt$ || chr(63) || $rt$")
	}
	return strings.Join(parts, "$rt$")
}

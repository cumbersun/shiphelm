-- Read-only first-pass count; PostgreSQL JSONPath support is required.
-- Counts current unfiled, undeleted views. Add an agreed created_at cutoff when known.
-- Related/object-valued filters are conservatively classified as manual review.
-- Folder-name conflicts/length and reviewed cutoff remain part of the later full precheck.
SELECT
    COUNT(*) AS unfiled_total,
    COUNT(*) FILTER (WHERE q.filter_matches) AS single_business_and_filter,
    COUNT(*) FILTER (WHERE q.filter_matches AND q.business_valid) AS auto_filing_candidates,
    COUNT(*) FILTER (WHERE NOT (q.filter_matches AND q.business_valid)) AS manual_review,
    COUNT(*) FILTER (WHERE q.filter_matches AND q.business_valid AND q.scope = 'space') AS space_candidates,
    COUNT(*) FILTER (WHERE q.filter_matches AND q.business_valid AND q.scope = 'personal') AS personal_candidates
FROM (
    SELECT
        v.scope,
        (
            a.lead_count = 1
            AND NOT COALESCE(a.complex_group, FALSE)
            AND NOT COALESCE(a.object_value, FALSE)
            AND a.lead_node->>'operator' IN ('equals', 'in')
            AND x.business_id IS NOT NULL
        ) IS TRUE AS filter_matches,
        (
            b.id IS NOT NULL AND b.deleted_at IS NULL AND b.status = 'ACTIVE'
            AND v.scope IN ('space', 'personal')
            AND u.id IS NOT NULL AND to_jsonb(u)->>'deleted_at' IS NULL
            AND sp.id IS NOT NULL AND to_jsonb(sp)->>'deleted_at' IS NULL
            AND (
                b.parent_id IS NULL
                OR (p.id IS NOT NULL AND p.deleted_at IS NULL
                    AND p.status = 'ACTIVE' AND p.parent_id IS NULL)
            )
            AND EXISTS (
                SELECT 1 FROM public.space_business sb
                WHERE sb.space_id = v.space_id
                  AND sb.business_id = COALESCE(b.parent_id, b.id)
                  AND sb.deleted_at IS NULL
            )
        ) IS TRUE AS business_valid
    FROM public.query_views v
    LEFT JOIN public.query_view_settings s ON s.view_id = v.id
    LEFT JOIN public.users u ON u.id = v.created_by
    LEFT JOIN public.spaces sp ON sp.id = v.space_id
    CROSS JOIN LATERAL (
        SELECT
            COUNT(*) FILTER (WHERE n.node->>'field' = 'lead_business') AS lead_count,
            (jsonb_agg(n.node) FILTER (WHERE n.node->>'field' = 'lead_business'))->0 AS lead_node,
            BOOL_OR(n.node ? 'children' AND (
                jsonb_typeof(n.node->'children') <> 'array'
                OR COALESCE(LOWER(n.node->>'logic'), '') <> 'and'
                OR n.node ? 'field'
            )) AS complex_group,
            BOOL_OR(jsonb_typeof(n.node->'value') = 'object') AS object_value
        FROM jsonb_path_query(
            COALESCE(v.filter, '{}'::jsonb),
            'strict $.** ? (@.type() == "object")'
        ) AS n(node)
    ) a
    CROSS JOIN LATERAL (
        SELECT CASE jsonb_typeof(a.lead_node->'value')
            WHEN 'string' THEN a.lead_node->>'value'
            WHEN 'array' THEN CASE
                WHEN jsonb_array_length(a.lead_node->'value') = 1
                 AND jsonb_typeof(a.lead_node->'value'->0) = 'string'
                THEN a.lead_node->'value'->>0
            END
        END AS business_id
    ) x
    LEFT JOIN public.business b ON b.id::text = x.business_id
    LEFT JOIN public.business p ON p.id = b.parent_id
    WHERE v.deleted_at IS NULL
      AND s.folder_id IS NULL
      AND COALESCE(s.settings->>'folderId', '') = ''
) q;

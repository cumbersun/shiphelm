-- DEPRECATED: psql reference only. For Archery use archery/README.md; do not submit this file to Archery.
-- Shared by precheck and migration. Session-local objects only; no business writes.
-- Requires psql -v cutoff='ISO-8601 timestamp with timezone'.
\if :{?cutoff}
\else
\echo 'ERROR: pass -v cutoff=<historical cutoff with timezone>'
\quit 3
\endif
CREATE TEMP VIEW legacy_view_snapshot AS
SELECT v.id, jsonb_build_object(
 'view', to_jsonb(v),
 'settings', (SELECT to_jsonb(s) FROM public.query_view_settings s WHERE s.view_id=v.id),
 'members', COALESCE((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.id) FROM public.query_view_members m WHERE m.view_id=v.id),'[]'::jsonb),
 'spaces', COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY s.space_id) FROM public.view_spaces s WHERE s.view_id=v.id),'[]'::jsonb),
 'quickFilters', COALESCE((SELECT jsonb_agg(to_jsonb(q) ORDER BY q.id) FROM public.query_view_quick_filters q WHERE q.view_id=v.id),'[]'::jsonb)
) AS snapshot FROM public.query_views v;

CREATE TEMP TABLE legacy_plan AS
WITH RECURSIVE walk AS (
 SELECT v.id, v.filter AS node FROM public.query_views v
 WHERE v.deleted_at IS NULL AND v.created_at < :'cutoff'::timestamptz
 UNION ALL
 SELECT w.id, c.node FROM walk w
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(w.node->'children')='array' THEN w.node->'children' ELSE '[]'::jsonb END) c(node)
), analysis AS (
 SELECT id,
 count(*) FILTER (WHERE node->>'field'='lead_business') AS lead_count,
 bool_or(node ? 'children' AND (jsonb_typeof(node->'children')!='array' OR COALESCE(lower(node->>'logic'),'')!='and')) AS complex,
 max(CASE WHEN node->>'field'='lead_business' AND node->>'operator' IN ('equals','in') THEN
 CASE WHEN jsonb_typeof(node->'value')='string' THEN node->>'value'
 WHEN jsonb_typeof(node->'value')='array' AND jsonb_array_length(node->'value')=1 AND jsonb_typeof(node->'value'->0)='string' THEN node->'value'->>0 END END) AS business_text
 FROM walk GROUP BY id
), candidates AS (
 SELECT v.*, snap.snapshot,
 CASE WHEN v.scope='space' THEN 'all' WHEN v.scope='personal' THEN 'custom' END AS target_visibility,
 b.id AS business_id,
 CASE WHEN p.id IS NULL THEN b.name ELSE p.name || ' / ' || b.name END AS folder_name,
 f.id AS existing_folder_id, to_jsonb(f) AS folder_snapshot,
 jsonb_build_object('business',to_jsonb(b),'parent',to_jsonb(p)) AS business_snapshot,
 CASE
 WHEN s.folder_id IS NOT NULL OR COALESCE(s.settings->>'folderId','')!='' THEN 'already_filed'
 WHEN v.scope NOT IN ('space','personal') OR v.scope IS NULL THEN 'unsupported_scope'
 WHEN v.space_id IS NULL OR sp.id IS NULL OR to_jsonb(sp)->>'deleted_at' IS NOT NULL THEN 'invalid_space'
 WHEN u.id IS NULL OR to_jsonb(u)->>'deleted_at' IS NOT NULL THEN 'invalid_owner'
 WHEN COALESCE(a.lead_count,0)!=1 THEN 'not_one_lead_condition'
 WHEN a.complex THEN 'complex_filter'
 WHEN b.id IS NULL OR b.deleted_at IS NOT NULL OR COALESCE(b.status,'')!='ACTIVE' THEN 'invalid_business'
 WHEN b.parent_id IS NOT NULL AND (p.id IS NULL OR p.deleted_at IS NOT NULL OR COALESCE(p.status,'')!='ACTIVE' OR p.parent_id IS NOT NULL) THEN 'invalid_business_parent'
 WHEN NOT EXISTS (SELECT 1 FROM public.space_business sb WHERE sb.space_id=v.space_id AND sb.business_id=COALESCE(b.parent_id,b.id) AND sb.deleted_at IS NULL) THEN 'business_outside_space'
 WHEN f.id IS NULL AND (length(CASE WHEN p.id IS NULL THEN b.name ELSE p.name || ' / ' || b.name END)>20 OR trim(b.name)='') THEN 'folder_name_too_long'
 WHEN f.id IS NULL AND EXISTS (SELECT 1 FROM public.query_view_folders x WHERE x.space_id=v.space_id AND x.scope='space' AND x.owner_id IS NULL AND x.parent_id IS NULL AND x.deleted_at IS NULL AND x.name=CASE WHEN p.id IS NULL THEN b.name ELSE p.name || ' / ' || b.name END) THEN 'folder_name_conflict'
 ELSE 'single_lead_business' END AS reason
 FROM public.query_views v JOIN legacy_view_snapshot snap ON snap.id=v.id
 LEFT JOIN analysis a ON a.id=v.id
 LEFT JOIN public.business b ON b.id::text=a.business_text
 LEFT JOIN public.business p ON p.id=b.parent_id
 LEFT JOIN public.spaces sp ON sp.id=v.space_id
 LEFT JOIN public.users u ON u.id=v.created_by
 LEFT JOIN public.query_view_settings s ON s.view_id=v.id
 LEFT JOIN public.query_view_folders f ON f.space_id=v.space_id AND f.business_id=b.id AND f.scope='space' AND f.parent_id IS NULL AND f.deleted_at IS NULL
 WHERE v.deleted_at IS NULL AND v.created_at < :'cutoff'::timestamptz
), rows AS (
 SELECT false AS approved, false AS approve_public,
 id AS view_id, name AS view_name, created_by AS owner_id, space_id,
 scope, visibility AS old_visibility, target_visibility,
 CASE WHEN reason IN ('already_filed','unsupported_scope','invalid_space') THEN 'skip'
 WHEN reason='single_lead_business' AND (existing_folder_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM candidates other WHERE other.space_id=c.space_id AND other.folder_name=c.folder_name AND other.business_id!=c.business_id AND other.reason='single_lead_business' AND other.existing_folder_id IS NULL)) THEN 'auto_folder' ELSE 'unfiled' END AS action,
 CASE WHEN reason='single_lead_business' AND existing_folder_id IS NULL AND EXISTS (SELECT 1 FROM candidates other WHERE other.space_id=c.space_id AND other.folder_name=c.folder_name AND other.business_id!=c.business_id AND other.reason='single_lead_business' AND other.existing_folder_id IS NULL) THEN 'folder_name_conflict' ELSE reason END AS reason, business_id, folder_name, existing_folder_id,
 snapshot, business_snapshot, folder_snapshot, :'cutoff'::timestamptz AS cutoff
 FROM candidates c
)
SELECT rows.*, md5((to_jsonb(rows)-'approved'-'approve_public')::text) AS plan_hash FROM rows;

-- Normalize editable Workflow graphs to canonical field references.
-- Keep explicit per-field AI settings and all graph/lifecycle metadata outside
-- ENTITY_FIELDS definitions. Historical published snapshots are not rewritten.
DO $$
BEGIN
 IF to_regclass('public.workflows') IS NULL THEN
  RETURN;
 END IF;
 WITH normalized AS (
  SELECT w.id, jsonb_set(w.graph, '{nodes}', (
   SELECT COALESCE(jsonb_agg(
    CASE WHEN node->'outputSchema'->>'mode' = 'ENTITY_FIELDS' THEN
     jsonb_set(node, '{outputSchema,fields}', (
      SELECT COALESCE(jsonb_agg((jsonb_build_object('key',
       CASE field->>'key'
        WHEN 'needsTranslation' THEN 'requires_translation'
        WHEN 'expectedGoLive' THEN 'expected_release_at'
        WHEN 'estimateDays' THEN 'estimate_days'
        WHEN 'plannedStartAt' THEN CASE WHEN node->'outputSchema'->>'targetType' = 'WORK_ITEM' THEN 'work_item_planned_start_at' ELSE 'planned_start_at' END
        WHEN 'plannedEndAt' THEN CASE WHEN node->'outputSchema'->>'targetType' = 'WORK_ITEM' THEN 'work_item_planned_end_at' ELSE 'planned_end_at' END
        ELSE field->>'key'
       END) || CASE WHEN jsonb_typeof(field->'aiSuggestions') = 'boolean'
        THEN jsonb_build_object('aiSuggestions', field->'aiSuggestions')
        ELSE '{}'::jsonb
       END) ORDER BY field_order), '[]'::jsonb)
      FROM jsonb_array_elements(CASE WHEN jsonb_typeof(node->'outputSchema'->'fields') = 'array' THEN node->'outputSchema'->'fields' ELSE '[]'::jsonb END) WITH ORDINALITY AS fields(field, field_order)
     ))
    ELSE node END ORDER BY node_order), '[]'::jsonb)
   FROM jsonb_array_elements(w.graph->'nodes') WITH ORDINALITY AS nodes(node, node_order)
  )) AS graph
  FROM public.workflows w
  WHERE jsonb_typeof(w.graph->'nodes') = 'array'
 )
 UPDATE public.workflows w SET graph = normalized.graph
 FROM normalized WHERE w.id = normalized.id AND w.graph IS DISTINCT FROM normalized.graph;
END $$;

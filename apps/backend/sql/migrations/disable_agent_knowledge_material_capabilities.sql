-- REQ-6943: knowledge import is explicitly outside the accepted product scope.
-- Keep historical operations/audit records; only deactivate the new Agent catalog entries.
BEGIN;
UPDATE public.permission_items SET deleted_at=COALESCE(deleted_at,now()),updated_at=now()
WHERE item_key IN ('AGENT_KNOWLEDGE_MATERIAL_PREVIEW','AGENT_KNOWLEDGE_MATERIAL_SAVE');
UPDATE public.audit_rules SET enabled=false,updated_at=now()
WHERE method='POST' AND path_pattern='/api/agent/knowledge/wikis/:wikiId/materials'
  AND action_type='AGENT_KNOWLEDGE_MATERIAL_SAVE';
COMMIT;

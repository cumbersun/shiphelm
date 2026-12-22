-- REQ-6493: route-catalog row only. Authorization remains mapped to the
-- existing platform query permission; do not grant this AGENT_* item directly.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM public.permission_items WHERE item_key = 'AGENT_ABEE_TODOS_GET') THEN
    UPDATE public.permission_items SET
      name = 'Agent 读取群待办', api_path = '/api/agent/abee-todos',
      http_method = 'GET', resource_type = 'LARK_CHAT', operation_type = 'READ',
      description = '按可信 Lark 上下文读取当前群或本人群待办', deleted_at = NULL,
      updated_at = now()
    WHERE item_key = 'AGENT_ABEE_TODOS_GET';
  ELSE
    INSERT INTO public.permission_items
      (item_key, name, api_path, http_method, resource_type, operation_type, description)
    VALUES
      ('AGENT_ABEE_TODOS_GET', 'Agent 读取群待办',
       '/api/agent/abee-todos', 'GET', 'LARK_CHAT', 'READ',
       '按可信 Lark 上下文读取当前群或本人群待办');
  END IF;
END $$;

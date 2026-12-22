-- REQ-5237: route-catalog row only. Authorization remains mapped to the
-- existing platform query permission; do not grant this AGENT_* item directly.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM public.permission_items WHERE item_key = 'AGENT_ABEE_DAILY_SUMMARIES_GET') THEN
    UPDATE public.permission_items SET
      name = 'Agent 读取群日报', api_path = '/api/agent/abee-daily-summaries',
      http_method = 'GET', resource_type = 'LARK_CHAT', operation_type = 'READ',
      description = '按日期范围读取当前 Lark 群已发布日报', deleted_at = NULL,
      updated_at = now()
    WHERE item_key = 'AGENT_ABEE_DAILY_SUMMARIES_GET';
  ELSE
    INSERT INTO public.permission_items
      (item_key, name, api_path, http_method, resource_type, operation_type, description)
    VALUES
      ('AGENT_ABEE_DAILY_SUMMARIES_GET', 'Agent 读取群日报',
       '/api/agent/abee-daily-summaries', 'GET', 'LARK_CHAT', 'READ',
       '按日期范围读取当前 Lark 群已发布日报');
  END IF;
END $$;

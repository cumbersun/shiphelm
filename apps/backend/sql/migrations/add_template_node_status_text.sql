-- 模板节点新增 status_text 字段（进行中自定义文案）
ALTER TABLE public.requirement_template_nodes ADD COLUMN IF NOT EXISTS status_text VARCHAR(255);

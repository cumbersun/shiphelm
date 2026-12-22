-- 模板表新增 selectable 字段，标记是否可在需求创建时被选择
ALTER TABLE public.requirement_templates ADD COLUMN IF NOT EXISTS selectable BOOLEAN DEFAULT true;

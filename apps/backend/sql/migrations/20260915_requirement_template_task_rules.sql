-- Deploy before the application. No historical nodes, tasks or filters are rewritten.
BEGIN;
ALTER TABLE public.requirement_template_nodes ADD COLUMN IF NOT EXISTS default_task_rules jsonb;
ALTER TABLE public.requirement_nodes ADD COLUMN IF NOT EXISTS default_task_rules jsonb;
ALTER TABLE public.work_items ADD COLUMN IF NOT EXISTS task_kind varchar(16);
ALTER TABLE public.work_items ADD COLUMN IF NOT EXISTS source_task_rule_key varchar(64);
ALTER TABLE public.work_items DROP CONSTRAINT IF EXISTS work_items_task_kind_check;
ALTER TABLE public.work_items ADD CONSTRAINT work_items_task_kind_check CHECK (task_kind IN ('delivery','operation'));
ALTER TABLE public.requirement_template_phases DROP CONSTRAINT IF EXISTS requirement_template_phases_phase_code_check;
ALTER TABLE public.requirement_template_phases ADD CONSTRAINT requirement_template_phases_phase_code_check CHECK (phase_code IN ('START','RESEARCH','DESIGN','IMPLEMENT','ACCEPTANCE','RELEASE','REVIEW','SCHEDULING','TEST','PRE_RELEASE'));
ALTER TABLE public.requirement_template_phases DROP CONSTRAINT IF EXISTS requirement_template_phases_phase_order_check;
ALTER TABLE public.requirement_template_phases ADD CONSTRAINT requirement_template_phases_phase_order_check CHECK (phase_order >= 1);
ALTER TABLE public.requirement_phases DROP CONSTRAINT IF EXISTS requirement_phases_phase_code_check;
ALTER TABLE public.requirement_phases ADD CONSTRAINT requirement_phases_phase_code_check CHECK (phase_code IN ('START','RESEARCH','DESIGN','IMPLEMENT','ACCEPTANCE','RELEASE','REVIEW','SCHEDULING','TEST','PRE_RELEASE'));
ALTER TABLE public.requirement_phases DROP CONSTRAINT IF EXISTS requirement_phases_phase_order_check;
ALTER TABLE public.requirement_phases ADD CONSTRAINT requirement_phases_phase_order_check CHECK (phase_order >= 1);
ALTER TABLE public.requirements DROP CONSTRAINT IF EXISTS requirements_current_phase_code_check;
ALTER TABLE public.requirements ADD CONSTRAINT requirements_current_phase_code_check CHECK (current_phase_code IN ('START','RESEARCH','DESIGN','IMPLEMENT','ACCEPTANCE','RELEASE','REVIEW','SCHEDULING','TEST','PRE_RELEASE'));
COMMIT;

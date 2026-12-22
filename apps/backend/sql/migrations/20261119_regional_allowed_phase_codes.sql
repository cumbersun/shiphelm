-- Allows independently configured assessment and local review phases. No template data changes.
BEGIN;

ALTER TABLE public.requirement_template_phases DROP CONSTRAINT IF EXISTS requirement_template_phases_phase_code_check;
ALTER TABLE public.requirement_template_phases ADD CONSTRAINT requirement_template_phases_phase_code_check
    CHECK (phase_code IN ('START','RESEARCH','DESIGN','IMPLEMENT','ACCEPTANCE','RELEASE','REVIEW','SCHEDULING','TEST','PRE_RELEASE','ASSESSMENT','LOCAL_REVIEW'));
ALTER TABLE public.requirement_phases DROP CONSTRAINT IF EXISTS requirement_phases_phase_code_check;
ALTER TABLE public.requirement_phases ADD CONSTRAINT requirement_phases_phase_code_check
    CHECK (phase_code IN ('START','RESEARCH','DESIGN','IMPLEMENT','ACCEPTANCE','RELEASE','REVIEW','SCHEDULING','TEST','PRE_RELEASE','ASSESSMENT','LOCAL_REVIEW'));
ALTER TABLE public.requirements DROP CONSTRAINT IF EXISTS requirements_current_phase_code_check;
ALTER TABLE public.requirements ADD CONSTRAINT requirements_current_phase_code_check
    CHECK (current_phase_code IN ('START','RESEARCH','DESIGN','IMPLEMENT','ACCEPTANCE','RELEASE','REVIEW','SCHEDULING','TEST','PRE_RELEASE','ASSESSMENT','LOCAL_REVIEW'));

COMMIT;

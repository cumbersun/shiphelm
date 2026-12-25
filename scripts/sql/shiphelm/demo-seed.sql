BEGIN;

-- Fictional synthetic fixture IDs reserved for the ShipHelm Observatory demo.
-- Contains zero real employee emails, names, internal domains, or live credentials.
INSERT INTO public.users (id, user_key, username, status)
VALUES ('34907265-da6d-48c2-9b54-000000000001', 'shiphelm-demo-inactive-owner', '', 'INACTIVE')
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.spaces (id, name, description, status, is_default, created_by, updated_by)
VALUES (
    '34907265-da6d-48c2-9b54-000000000010',
    'Demo Observatory Space',
    'Synthetic demo space for stargazing workflow examples.',
    'ACTIVE',
    true,
    '34907265-da6d-48c2-9b54-000000000001',
    '34907265-da6d-48c2-9b54-000000000001'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.business (id, name, description, status, iteration_mode, created_by, updated_by)
VALUES (
    '34907265-da6d-48c2-9b54-000000000011',
    'Stargazing Operations',
    'Synthetic business line for the Observatory demo fixture.',
    'ACTIVE',
    'none',
    '34907265-da6d-48c2-9b54-000000000001',
    '34907265-da6d-48c2-9b54-000000000001'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.space_business (id, space_id, business_id, configured_by, created_by, updated_by)
VALUES (
    '34907265-da6d-48c2-9b54-000000000012',
    '34907265-da6d-48c2-9b54-000000000010',
    '34907265-da6d-48c2-9b54-000000000011',
    '34907265-da6d-48c2-9b54-000000000001',
    '34907265-da6d-48c2-9b54-000000000001',
    '34907265-da6d-48c2-9b54-000000000001'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.projects (
    id, project_key, owner_user_id, space_id, business_id, lead_business_id, name, description, status
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000002', 'shiphelm-demo-observatory',
    '34907265-da6d-48c2-9b54-000000000001',
    '34907265-da6d-48c2-9b54-000000000010',
    '34907265-da6d-48c2-9b54-000000000011',
    '34907265-da6d-48c2-9b54-000000000011',
    'Demo Observatory',
    'Fictional project for organizing a stargazing event.', 'DONE'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.project_business (project_id, business_id)
VALUES (
    '34907265-da6d-48c2-9b54-000000000002',
    '34907265-da6d-48c2-9b54-000000000011'
)
ON CONFLICT (project_id, business_id) DO NOTHING;

INSERT INTO public.requirements (
    id, requirement_no, project_id, business_id, lead_business_id,
    title, description, summary, status, current_phase_code
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000003', 'DEMO-OBS-1',
    '34907265-da6d-48c2-9b54-000000000002',
    '34907265-da6d-48c2-9b54-000000000011',
    '34907265-da6d-48c2-9b54-000000000011',
    'Prepare an observing checklist',
    'Draft a checklist for a fictional night-sky event.',
    'Synthetic observing checklist requirement.',
    'DONE', 'RELEASE'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.requirement_business (requirement_id, business_id)
VALUES (
    '34907265-da6d-48c2-9b54-000000000003',
    '34907265-da6d-48c2-9b54-000000000011'
)
ON CONFLICT (requirement_id, business_id) DO NOTHING;

INSERT INTO public.requirement_business_line (requirement_id, business_id, business_type)
VALUES
    ('34907265-da6d-48c2-9b54-000000000003', '34907265-da6d-48c2-9b54-000000000011', 'INITIATOR'),
    ('34907265-da6d-48c2-9b54-000000000003', '34907265-da6d-48c2-9b54-000000000011', 'LEAD')
ON CONFLICT (requirement_id, business_id, business_type) DO NOTHING;

INSERT INTO public.requirement_phases (
    id, requirement_id, phase_code, phase_name, phase_order, status, progress_percent
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000004', '34907265-da6d-48c2-9b54-000000000003',
    'RELEASE', 'Release', 5, 'DONE', 100
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.requirement_nodes (
    id, requirement_id, requirement_phase_id, role_id, node_code, title, node_type, status, sort_order
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000005', '34907265-da6d-48c2-9b54-000000000003',
    '34907265-da6d-48c2-9b54-000000000004', (SELECT id FROM public.roles WHERE role_key = 'PM'),
    'DEMO-CHECKLIST', 'Review checklist', 'TASK', 'done', 1
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.work_items (
    id, requirement_id, requirement_node_id, work_item_type, title, description, status
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000007',
    '34907265-da6d-48c2-9b54-000000000003',
    '34907265-da6d-48c2-9b54-000000000005',
    'task',
    'Verify sample observing checklist',
    'Completed fictional work item for demo seed verification.',
    'completed'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.requirement_tasks (
    id, task_no, requirement_id, requirement_node_id, work_item_id, prompt, result_summary, status
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000006', 'DEMO-OBS-TASK-1',
    '34907265-da6d-48c2-9b54-000000000003', '34907265-da6d-48c2-9b54-000000000005',
    '34907265-da6d-48c2-9b54-000000000007',
    'Review sample checklist.',
    '{"summary":"Verified sample entries for a fictional observing night."}', 'success'
)
ON CONFLICT (id) DO NOTHING;

COMMIT;

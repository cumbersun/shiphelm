BEGIN;

-- Fictional fixture IDs reserved for the ShipHelm Observatory demo.
INSERT INTO public.users (id, user_key, username, status)
VALUES ('34907265-da6d-48c2-9b54-000000000001', 'shiphelm-demo-inactive-owner', '', 'INACTIVE')
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.projects (id, project_key, owner_user_id, name, description, status)
VALUES (
    '34907265-da6d-48c2-9b54-000000000002', 'shiphelm-demo-observatory',
    '34907265-da6d-48c2-9b54-000000000001', 'Demo Observatory',
    'Fictional project for organizing a stargazing event.', 'DONE'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.requirements (
    id, requirement_no, project_id, title, description, status, current_phase_code
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000003', 'DEMO-OBS-1',
    '34907265-da6d-48c2-9b54-000000000002', 'Prepare an observing checklist',
    'Draft a checklist for a fictional night-sky event.', 'DONE', 'RELEASE'
)
ON CONFLICT (id) DO NOTHING;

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

INSERT INTO public.requirement_tasks (
    id, task_no, requirement_id, requirement_node_id, prompt, result_summary, status
)
VALUES (
    '34907265-da6d-48c2-9b54-000000000006', 'DEMO-OBS-TASK-1',
    '34907265-da6d-48c2-9b54-000000000003', '34907265-da6d-48c2-9b54-000000000005',
    'Review sample checklist.',
    '{"summary":"Verified sample entries for a fictional observing night."}', 'success'
)
ON CONFLICT (id) DO NOTHING;

COMMIT;

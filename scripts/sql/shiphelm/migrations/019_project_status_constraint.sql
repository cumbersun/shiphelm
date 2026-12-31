-- Fix projects_status_check constraint to include all statuses accepted by backend logic.
-- Backend logic (normalizeProjectStatusInput) accepts: pending_approval, approved, executing,
-- verifying, pending_closure, closed, cancelled, terminated, planning, in_progress, completed,
-- TODO, DOING, DONE, design. The existing DB constraint is missing several of these values.
ALTER TABLE public.projects DROP CONSTRAINT IF EXISTS projects_status_check;
ALTER TABLE public.projects
  ADD CONSTRAINT projects_status_check
  CHECK (status IN (
    'TODO', 'DOING', 'DONE',
    'planning', 'design', 'in_progress', 'completed',
    'pending_approval', 'approved', 'executing', 'verifying',
    'pending_closure', 'closed', 'cancelled', 'terminated'
  ));

-- Allow distinct template-generated tasks on the same node and rule to share an assignee.
BEGIN;
DROP INDEX IF EXISTS public.uk_work_items_node_rule_assignee;
COMMIT;

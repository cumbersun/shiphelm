CREATE TABLE IF NOT EXISTS public.workbench_message_reads (
    user_id UUID NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    comment_id UUID NOT NULL REFERENCES public.requirement_comments(id) ON DELETE CASCADE,
    read_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, comment_id)
);

CREATE INDEX IF NOT EXISTS idx_workbench_message_reads_comment_id
    ON public.workbench_message_reads (comment_id);

CREATE INDEX IF NOT EXISTS idx_work_items_workbench_board
    ON public.work_items (assignee_user_id, status, completed_at)
    WHERE deleted_at IS NULL AND status <> 'skipped';

CREATE INDEX IF NOT EXISTS idx_task_artifacts_workbench_final
    ON public.task_artifacts (work_item_id, updated_at DESC)
    WHERE deleted_at IS NULL AND status = 'ACTIVE' AND artifact_type = 'FINAL';

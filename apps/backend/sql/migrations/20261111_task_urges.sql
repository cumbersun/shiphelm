-- 任务催办记录。一次点击一条，飞书失败不删除工作台消息。
BEGIN;

CREATE TABLE IF NOT EXISTS task_urges (
    id uuid PRIMARY KEY,
    work_item_id uuid NOT NULL,
    requirement_id uuid NOT NULL,
    operator_user_id uuid NOT NULL,
    recipient_user_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    lark_message_id text,
    delivery_status text NOT NULL DEFAULT 'pending',
    delivery_error text,
    delivered_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_task_urges_recipient_created
    ON task_urges (recipient_user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_task_urges_requirement
    ON task_urges (requirement_id);

COMMIT;

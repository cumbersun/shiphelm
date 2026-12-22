-- REQ-6493: freeze the exact origin URL at the last local boundary before a
-- Task create request, so a later GUID can be matched without rereading a
-- recalled/edited message or trusting a mutable task title.
ALTER TABLE lark_abee_group_todos
    ADD COLUMN IF NOT EXISTS source_url text;
COMMENT ON COLUMN lark_abee_group_todos.source_url IS
    'Exact message HTTPS origin submitted with the create request; nullable until PRECHECKING is promoted';

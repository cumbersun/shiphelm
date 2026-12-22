-- 1. 检查 bugs.assignee_user_id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'bugs' AND column_name = 'assignee_user_id';

-- 2. 检查 bugs.id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'bugs' AND column_name = 'id';

-- 3. 检查 bug_work_items.bug_id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'bug_work_items' AND column_name = 'bug_id';

-- 4. 检查 bug_work_items.assignee_user_id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'bug_work_items' AND column_name = 'assignee_user_id';

-- 5. 检查 bugs.discoverer_id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'bugs' AND column_name = 'discoverer_id';

-- 6. 检查 users.id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'users' AND column_name = 'id';

-- 7. 检查 work_items.assignee_user_id 的实际类型
SELECT column_name, data_type, udt_name
FROM information_schema.columns
WHERE table_name = 'work_items' AND column_name = 'assignee_user_id';

-- 8. 复现报错 SQL（把下面几个 UUID 替换为实际值）
-- SELECT b.assignee_user_id, b.id as bug_id, b.title, b.status, u.username as reporter_name
-- FROM bug_work_items bwi
-- JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
-- LEFT JOIN users u ON u.id = b.discoverer_id AND u.deleted_at IS NULL
-- WHERE bwi.work_item_id IS NOT NULL
--   AND b.assignee_user_id::text IN ('uuid1', 'uuid2')
--   AND b.status NOT IN ('closed', 'suspended');

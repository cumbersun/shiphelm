-- REQ-3036 口径调整（2026-09-03 PD 拍板）：不再用 system/personal 分类管理，
-- 改用「有没有到期时间」区分新老：
--   * 老凭证（expires_at IS NULL）→ 页面显示「永久」，不占额度、不参与重名校验；
--   * 新建凭证（30/90/180 天）→ 计入 5 个上限、名称同人唯一。
-- 对生产存量零打扰：不改 secret、不加到期时间，只是让本人在页面上看得见、管得着。
--
-- 幂等，可重复执行。**步骤顺序不能调**：必须先撤旧索引再回填类型，
-- 否则存量里同一用户的重名历史数据会把 UPDATE 直接挡下（test 库实测有 1 组）。

-- 1) 先撤掉按 personal 约束的旧唯一索引
DROP INDEX IF EXISTS uniq_agent_api_credentials_personal_name;

-- 2) 存量全部归个人：Multica 等自动生成的凭证也纳入统一管理。
--    （Multica 的 GetOrCreate 在凭证被删后会自动重建，不会因此断服务。）
UPDATE agent_api_credentials
SET credential_type = 'personal'
WHERE credential_type IS DISTINCT FROM 'personal';

-- 3) 默认值改为 personal，此后任何路径新增的凭证都归个人
ALTER TABLE agent_api_credentials ALTER COLUMN credential_type SET DEFAULT 'personal';

-- 4) 名称唯一只约束「有到期时间」的凭证；永久凭证的历史重名原样保留
CREATE UNIQUE INDEX IF NOT EXISTS uniq_agent_api_credentials_dated_name
    ON agent_api_credentials (user_id, lower(btrim(name)))
    WHERE deleted_at IS NULL AND expires_at IS NOT NULL;

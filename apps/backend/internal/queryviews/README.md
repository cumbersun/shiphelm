# 查询视图组织与配置

`types.go` 定义角色权限与展示配置校验，`store.go` 持久化两级目录、收藏和共享配置，`copy.go` 在事务中复制视图及二级目录。业务工作项数据不在此模块修改。

`logic/query_view_management.go` 负责登录身份、空间/业务线范围、既有视图 ACL 和固定工作项来源校验；`PATCH /api/query/views/:id` 通过 `SaveSettingsWithMutation` 把查询配置、ACL、空间、展示和固定成员放在同一个 revision 锁与事务内。

运行依赖：依次应用 `sql/migrations/add_query_view_management.sql` 和增量 `sql/migrations/add_query_view_folder_scopes.sql`。`QUERY_VIEWS_TEST_DSN` 仅用于隔离测试数据库（库名须以 `_test` 结尾），可运行 `go test ./internal/queryviews ./internal/handler -run 'TestPostgresOrganization|TestQueryViewManagementPostgresHTTPContract'` 验证真实 SQL、HTTP 出口及事务回滚。

`Settings.SourceSpaceIDs`（JSON `sourceSpaceIds`）保存多个同类型数据源空间，`SourceSpaceID` 保留首项兼容旧客户端。创建及更换时验证每个空间的存在性、访问权限和原有配置兼容性。复制及另存为继承完整范围；旧请求省略数组时保留原范围。`SourceSpaces` 用于查询及固定成员校验；旧记录无字段时保持原多空间查询范围。使用现有 settings JSONB，无新增迁移。 视图编辑权限不授予数据源空间访问权限；未改变来源时允许保留原来源并编辑其他信息，改变来源时仍校验全部剩余空间。前端对不可访问来源显示「无权限的数据源」而非 UUID，变更后存在无权来源时在保存前提示并阻止提交；可恢复原来源且保留其他编辑草稿。空间列表加载中或加载失败不视作无权限。

收藏文件夹仍批量收藏当时已有的子文件夹与视图。后续通过新建或另存为创建视图时，`model/query_view_management.go` 在创建事务内为所属文件夹的全部收藏用户写入独立的视图收藏记录；用户可单独取消，读取或新建其他视图不会恢复该记录。取消收藏所属文件夹后，该用户不再自动收藏其中后续创建的视图。移动或复制的现有规则不变，不新增字段或修改 API 合约。

视图权限独立于目录：创建、移动、修改目录授权均不覆盖视图的 scope、visibility 或成员。空间目录管理仍由系统管理员、空间管理员、PMO 控制，普通成员可在可访问目录中创建自己的视图。删除二级目录时，其中全部视图移至一级目录，同时更新 folder_id 与 settings.folderId、递增 revision，保留配置、授权、快捷筛选、收藏及置顶。删除空间一级目录时，目录管理者可级联软删除其下空间视图和子目录；其中的个人视图保留并移至未归档，清除 folder_id 与 settings.folderId、递增 revision，原配置、授权、快捷筛选、收藏及置顶均保留。删除个人一级目录仍逐个校验视图删除权限，无权删除任一视图时整次拒绝。目录删除、视图软删除/解除归档及相关快捷筛选和收藏/置顶清理在同一事务内完成，不修改真实工作项；复制二级目录只复制目录。单独操作视图时，配置、信息修改及删除分别使用视图自身权限。

个人视图可显式添加协作者：保留 personal 归属，成员授权参与列表发现、详情和配置保存，撤权立即生效；协作者可以修改视图基本信息、成员授权、可见范围、数据源和归档位置；删除权限独立校验。系统管理员和目录管理员仍无个人视图的隐式访问权。

`Settings.ReadBusinessIDs` 保存只读业务线授权；读取使用最新业务线与用户组成员关系，根业务线包含其二级成员，二级继承一级成员且不包含兄弟独立成员。目录 Catalog 返回成员 ID 构建三级选择器。旧请求省略时保留业务线授权；协作者可以修改此字段，保存时校验目标业务线。验证覆盖真实 PostgreSQL HTTP 创建、发现、直接访问、动态入退组、父子隔离及 settings 越权。

历史视图的预检、人工审核迁移、验收与回滚脚本见 [`sql/manual/query_view_legacy_20261030`](../../sql/manual/query_view_legacy_20261030/README.md)。生产使用其中的 Archery 保守兼容版（`archery/README.md`），每文件单条纯 SQL，按预检/备份/迁移/验收/回滚分别提交，不依赖跨语句事务或会话状态；旧 psql 脚本只作参考，不提交 Archery。这些脚本不会自动执行。未归档视图（含无 settings 行）与已归档视图统一按创建者、协作者、只读成员及系统管理员规则计算权限，目录缺失不再提升信息维护或删除权限。

创建副本以源视图可读为准，列表和详情均返回可复制。复制与另存无需空间新建角色；保留原配置和快捷筛选。原文件夹不可访问时副本进入未归档，另选文件夹仍校验其可访问性和所属空间。

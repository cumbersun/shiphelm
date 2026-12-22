# Views / Admin

## 核心职责

平台管理后台，覆盖空间、业务线、用户组、角色、权限与 Agent 配置。

## 关键文件与入口

- `AdminLayout.tsx` — 管理后台布局。
- `SpacesPage.tsx` — 空间管理。
- `BusinessLinesPage.tsx` — 业务线管理（嵌在「空间配置」Tab，树形 DataTable）。
- `GroupsPage.tsx` — 用户组管理（嵌在「空间配置」Tab）。
- `RoleManagementPage.tsx` — 角色管理。
- `PermissionsPage.tsx` — 权限管理。
- `AgentManagementPage.tsx` — Agent 管理。
- `AdminFormDialog.tsx` — 管理弹窗外壳、表单项 `AdminFormField` 与控件外观。

## 典型业务调用链

```textnsrc/views/admin/AdminLayout  → SpacesPage / RoleManagementPage / AgentManagementPage  → src/api/spaceApi.ts / src/api/roleManagementApi.ts  → backend
```

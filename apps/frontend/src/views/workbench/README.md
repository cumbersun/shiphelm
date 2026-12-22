# Views / Workbench

## 核心职责

个人工作台，展示当前用户的待办、需求、通知等汇总信息。

## 关键文件与入口

- `WorkbenchHome.tsx` — 工作台首页。
- `WorkbenchListPage.tsx` — 工作台列表页。
- `WorkbenchListPage.test.ts` — 列表页测试。

## 典型业务调用链

```textnsrc/views/workbench/WorkbenchHome  / WorkbenchListPage  → src/api/workbenchApi.ts  → backend
```

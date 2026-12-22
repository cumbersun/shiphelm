# Views / Requirement Create

## 核心职责

需求创建流程，引导用户按模板/项目空间填写需求信息并完成校验。

## 关键文件与入口

- `CreateRequirementPage.tsx` — 创建需求主页面。
- `createRequirementSchema.ts` — 表单校验 Schema。
- `requirementCreateRenewal.test.ts` — 创建需求相关测试。

## 典型业务调用链

```textnsrc/views/requirement-create/CreateRequirementPage  → createRequirementSchema  → src/api/requirementApi.ts / src/api/requirementTemplateApi.ts  → backend
```

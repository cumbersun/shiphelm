# 公共 HTML 编辑器（Tiptap 试点）

接入范围：
- 详情描述统一走 `InlineRichTextField`（预览即编辑区、点击处落光标、失焦乐观保存、右上角状态与重试）：需求、需求下任务、独立任务、项目、BUG、反馈描述。
- 创建表单（需求、项目、任务、BUG、反馈）直接使用带工具栏的 `RichTextEditor`；表单重置为空时编辑器同步清空。
- `.md` 文档正文编辑（`ArtifactPreviewModal`）使用 `format="markdown"`，Milkdown 不再用于文档编辑。
- 仍使用旧编辑器的地方：BUG 复盘、BUG 状态流转备注、验收报告、需求信息评审、反馈模块字段、看板旧版弹窗；需求质量评审的 PRD 编辑依赖 Milkdown 的问题定位高亮，暂不迁移。

接口仍读写 HTML（文档为 Markdown），不执行数据库迁移。

- `index.tsx`：React 生命周期、受控草稿、保存出口、失焦及 `/` 命令菜单。
- `Toolbar.tsx` / `commands.ts`：沿用紧凑顶部工具栏的尺寸、分组与溢出菜单；所有命令走 Tiptap 的选择和撤销栈。
- `extensions.ts` / `html.ts`：文档 Schema、自定义媒体及历史 HTML 兼容；未编辑时返回原始 HTML，不能兼容的正文/表格/媒体阻止保存。
- 历史图片经安全净化后没有有效地址（如 `blob:`、空地址）时，编辑区将其转为带文件名的文字占位，允许继续编辑、删除占位并重新上传；只有实际修改后保存才写回。可保留地址但加载失败的图片仍沿用原位断图提示并保留 URL，不因网络失败删除媒体。
- `useMediaUploads.ts` / `api.ts`：行内媒体上传接口、大小/格式校验、本地预览、失败重试/移除、取消和保存等待。不把 blob 地址写入数据库。
- `style.css`：全部规则局部限定在 `.crte` 下，使用产品语义令牌，不影响旧 wangEditor。

业务接口通过 `onChange`、`onBlur` 和 `getHtmlAfterUploads()` 衔接；需求保存、权限和生命周期仍属于消费页面，编辑器不绑定业务实体。

`/` 在段落开头或空白之后触发，支持中文/英文命令关键词、上下箭头选择、Enter 执行、Escape 关闭；输入法组合输入、代码块和 URL 不触发命令执行。

当前与 Domternal/Milkdown（质量评审）共存，工作区固定 ProseMirror 的 model/transform/view 版本以保持插件类型身份一致。升级时需一起验证现有动态区、Markdown 和新编辑器，不能单独升级其中一个内核副本。

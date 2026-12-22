---
name: lark-report-publisher
description: 飞书文档发布skill。将测试报告和 Excel 执行结果自动发布到飞书。支持表格列宽自适应、Mermaid图渲染、高亮块（Callout）等丰富文档组件。Excel 直接上传到飞书 Drive 并返回可访问 URL。
---

# 飞书文档发布 (Lark Report Publisher)

## 触发条件

当测试报告（`08_test_report.md`）或测试方案（`02.5_test_plan.md`）生成完成后激活。需要满足：
- 产物目录中存在对应的 Markdown 文件
- `mcp-config.json` 中已配置飞书 `feishu_app_id` 和 `feishu_app_secret`

## 前置条件

### 1. 飞书凭证配置

确保 `.cursor/skills/config/mcp-config.json` 中包含：
```json
{
  "feishu_mcp": {
    "feishu_app_id": "cli_xxx",
    "feishu_app_secret": "xxx"
  },
  "lark_publish": {
    "folder_token": "",
    "lark_domain": "company.larksuite.com"
  }
}
```

### 2. Python 依赖

```bash
pip install requests openpyxl
```

## 核心脚本

| 脚本 | 功能 |
|------|------|
| `scripts/markdown_parser.py` | Markdown 到飞书文档块解析器（含表格列宽计算、Mermaid 检测、高亮块解析） |
| `scripts/lark_publisher.py` | 飞书文档自动发布主脚本（含 Excel 上传+URL、Mermaid 渲染、高亮块） |

### 脚本调用方式

```bash
python .cursor/skills/lark-report-publisher/scripts/lark_publisher.py \
  --report {artifacts_dir}/08_test_report.md \
  --excel {artifacts_dir}/07_test_results.xlsx \
  --project "{project_name}" \
  --domain "company.larksuite.com"
```

**参数说明：**

| 参数 | 必选 | 说明 |
|------|------|------|
| `--report` | 否 | Markdown 文件路径（测试报告或测试方案） |
| `--excel` | 否 | Excel 测试结果文件（直接上传到飞书 Drive，返回可访问 URL） |
| `--project` | 否 | 项目名称（默认 "AI测试"） |
| `--folder-token` | 否 | 飞书目标文件夹 token |
| `--domain` | 否 | 飞书/Lark 域名 |
| `--title` | 否 | 自定义文档标题 |

### 脚本输出

```json
{
  "report_url": "https://domain/docx/{doc_id}",
  "excel_url": "https://domain/file/{file_token}",
  "excel_token": "file_token"
}
```

## Excel 直接上传

Excel 文件（`07_test_results.xlsx`）已包含完整的测试执行数据（3 个 Sheet：测试结果、性能指标、汇总统计），**无需再创建飞书摘要文档**。脚本直接上传 Excel 到飞书 Drive 并返回可访问 URL。

### 上传流程

```
07_test_results.xlsx
  ↓
upload_file() → 上传到飞书 Drive，获取 file_token
  ↓
_set_editable() → 设置组织内可编辑权限
  ↓
_get_file_url() → POST /drive/v1/metas/batch_query 获取实际 URL
  ↓
失败? → _build_file_url_fallback() 拼接 https://{domain}/file/{token}
  ↓
返回 {"file_token": "xxx", "url": "https://...", "name": "xxx.xlsx"}
```

用户和团队成员可通过返回的 URL 直接在飞书中在线查看/下载 Excel。

## 工作流程

### Step 1: 读取发布配置

从 `mcp-config.json` 读取 `lark_publish` 配置，确定发布目标。

### Step 2: 执行发布脚本

1. **创建测试报告文档**（如提供 `--report`）
   - 创建飞书文档，解析 Markdown 写入飞书块
   - 表格列宽自适应、Mermaid 图渲染、高亮块
   - 大表格自动拆分（每表最多 9 行）

2. **上传 Excel 文件**（如提供 `--excel`）
   - 直接上传到飞书 Drive
   - 通过 API 获取可访问 URL
   - 设置组织内可编辑权限

### Step 3: 结果汇报

```
✅ 测试报告已发布到飞书

📄 测试报告: {report_url}
📊 Excel 数据: {excel_url}
```

## Markdown 到飞书文档块转换规则

| Markdown 元素 | 飞书块类型 | 转换说明 |
|---------------|-----------|---------|
| `# 标题` | heading1 ~ heading5 | block_type 3~7，# 数量对应级别 |
| `普通文本段落` | text | block_type 2，支持内联样式 |
| `**粗体**` | text_run + bold | text_element_style.bold: true |
| `` `行内代码` `` | text_run + inline_code | text_element_style.inline_code: true |
| `[链接](url)` | text_run + link | text_element_style.link.url |
| `~~删除线~~` | text_run + strikethrough | text_element_style.strikethrough: true |
| `- 列表项` | bullet | block_type 12 |
| `- [ ] 待办` / `- [x] 完成` | bullet + emoji | ☐ / ✅ 前缀 |
| `1. 列表项` | ordered | block_type 13 |
| `\| 表格 \|` | table（列宽自适应） | block_type 31，column_width 自动计算 |
| `` ```代码块``` `` | code | block_type 14，支持语言标记 |
| `` ```mermaid``` `` | 图片（PNG 渲染） | 通过 mermaid.ink 渲染，渲染失败降级为代码块 |
| `> 引用` | text + 灰色背景 | background_color: 14 |
| `> [!NOTE]` | 高亮块（Callout） | block_type 33，蓝色背景 + 📝 图标 |
| `> [!WARNING]` | 高亮块（Callout） | block_type 33，黄色背景 + ⚠️ 图标 |
| `> [!TIP]` | 高亮块（Callout） | block_type 33，绿色背景 + 💡 图标 |
| `> [!IMPORTANT]` | 高亮块（Callout） | block_type 33，红色背景 + 🚨 图标 |
| `> [!SUCCESS]` | 高亮块（Callout） | block_type 33，绿色背景 + ✅ 图标 |
| `---` | divider | block_type 22 |

## 表格列宽自适应规则

1. **文本宽度估算**：中文字符 14px、英文字符 8px、emoji 16px
2. **列宽范围**：最小 50px、最大 350px
3. **总宽度适配**：总列宽超过 660px 时按比例缩放；总列宽过窄时适当放大
4. **降级兜底**：如果飞书 API 不支持 column_width 参数，自动降级为默认等宽

## Mermaid 图渲染流程

**脚本方式（lark_publisher.py）：**

```
```mermaid 块 → mermaid.ink 渲染为 PNG → 上传图片 → 创建图片块 → 失败降级为代码块
```

**MCP 方式（推荐，用于 test-plan-designer）：**

1. `batch_create_feishu_blocks` 创建 `blockType: "whiteboard"` 块 → 获取 `board.token`
2. `fill_whiteboard_with_plantuml` 传入 Mermaid 代码 + `syntax_type: 2` → 渲染到白板

## 高亮块（Callout）使用指南

在 Markdown 中使用 GitHub/Obsidian 风格的 Callout 语法：

```markdown
> [!NOTE]
> 这是一条说明信息

> [!WARNING]
> 这是一条警告信息

> [!TIP]
> 这是一条提示信息
```

Callout 创建失败时自动降级为带 emoji 前缀的普通文本。

## 专业文档编写规范

### 结构层次
- 使用 `#` ~ `####` 标题层级，层次清晰
- 每个大章节前使用 `---` 分割线分隔
- 重要结论使用 `> [!IMPORTANT]` 高亮块突出

### 数据展示
- 数据对比使用表格（列宽自动适配）
- 关键指标使用粗体 `**指标值**`
- 状态标记使用 emoji：✅ 通过、❌ 失败、⚠️ 警告

### 工作流展示
- 流程图使用 ```` ```mermaid ```` 代码块，自动渲染为图片

## 技术约束与限制

- **表格行数限制**: 飞书 API 单次创建表格最多 9 行（含表头），超出自动拆分
- **表格列宽**: 通过 column_width 参数设置，如 API 不支持则降级为默认等宽
- **批量块限制**: 每次 API 调用最多写入 50 个块
- **API 限流**: 每次调用间隔 300ms
- **Excel URL**: 通过 batch_query API 获取实际 URL，失败时拼接 fallback URL
- **Mermaid 渲染**: 依赖 mermaid.ink 外部服务，渲染失败降级为代码块
- **高亮块兼容**: Callout 创建失败时降级为带 emoji 前缀的普通文本
- **错误容错**: 单个块写入失败不影响后续块
- API Key 等敏感信息不会写入飞书文档

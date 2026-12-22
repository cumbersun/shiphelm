---
name: requirement-analyzer
description: 需求文档解读skill。当用户提供Lark需求文档链接、技术文档链接或Figma设计稿链接时使用。通过Feishu-MCP/WebFetch/手动粘贴三级降级获取文档内容，结构化解析为标准需求分析报告。
---

# 需求文档解读 (Requirement Analyzer)

## 触发条件

当用户提供以下任一输入时激活：
- Lark/飞书 需求文档链接
- Lark/飞书 技术文档链接
- Figma 设计稿链接
- 手动粘贴的需求/技术文档内容

## 前置准备：Feishu-MCP 服务

### 自动启动飞书 MCP 服务

当用户提供 Lark 链接时，自动执行以下检查和启动流程：

**1. 读取配置**

读取 `.cursor/skills/config/mcp-config.json`，检查 `feishu_mcp` 配置：
- `enabled` 是否为 true
- `feishu_app_id` 和 `feishu_app_secret` 是否已填写

**2. 检查服务是否已运行**

通过 Shell 工具检查飞书 MCP 服务端口是否已被占用：
```bash
lsof -i :3333
```

**3. 自动启动服务**

如果服务未运行且凭证已配置，直接执行启动脚本（后台运行）：
```bash
bash .cursor/skills/config/start_feishu_mcp.sh
```

该脚本会自动从 `mcp-config.json` 读取凭证并启动飞书 MCP 服务。
启动后等待 5 秒，再验证服务是否正常。

**4. 验证服务可用**

启动后通过 Shell 工具检查连通性：
```bash
curl -s -m 3 "http://localhost:3333/sse?userKey=rasa_nlu_test" | head -3
```

如果返回了 `event: endpoint` 数据，说明服务正常。

### 首次使用引导

如果 `mcp-config.json` 中的凭证为空，引导用户完成以下配置：

**Step A: 创建飞书应用**
1. 前往 [飞书开放平台](https://open.feishu.cn) 创建自建应用
2. 获取 App ID 和 App Secret
3. 配置应用权限（需要文档读取权限）
4. 详细教程参考: [Feishu-MCP 配置指南](https://github.com/cso1z/Feishu-MCP/blob/main/FEISHU_CONFIG.md)

**Step B: 填写凭证**

引导用户编辑 `.cursor/skills/config/mcp-config.json`，填写以下字段：
- `feishu_mcp.feishu_app_id`: 飞书应用 ID
- `feishu_mcp.feishu_app_secret`: 飞书应用密钥
- `feishu_mcp.feishu_auth_type`: 推荐 `user`（用户级，权限更完整）

**Step C: 自动启动**

凭证填写完成后，skill 会自动执行启动脚本启动飞书 MCP 服务，无需用户手动操作。
首次使用 user 认证时，飞书 MCP 会返回 OAuth 授权链接，用户需要在浏览器中完成一次登录授权。

## 工作流程

### Step 1: 收集输入信息

向用户确认以下信息（使用 AskQuestion）：

1. **需求文档**: Lark链接 或 文档内容
2. **技术文档**: Lark链接 或 文档内容
3. **设计稿**: Figma链接（可选）
4. **项目背景**: 所属产品、涉及模块、影响范围

如果用户已在对话中提供了部分信息，跳过已提供的项。

### Step 2: 获取文档内容（三级降级策略）

按优先级尝试获取文档内容：

#### 级别1 - Feishu-MCP 获取（优先）

检查 mcps/ 目录下是否存在 feishu 相关 MCP server。如果存在：

**从 Lark 链接中提取文档 Token：**
```
Lark 文档链接格式: https://xxx.feishu.cn/docx/DOCUMENT_TOKEN
Lark Wiki链接格式: https://xxx.feishu.cn/wiki/WIKI_TOKEN
提取最后的 TOKEN 部分用于 API 调用
```

**调用 Feishu-MCP 工具获取文档：**

1. 先调用 `get_feishu_document_info` 获取文档基本信息（验证权限）
2. 再调用 `get_feishu_document_blocks` 获取完整文档块结构和内容
3. 如果是 Wiki 链接，先通过 `get_feishu_document_info` 转换为文档 ID

**Figma MCP 获取（如已配置）：**

检查 mcps/ 目录下是否存在 figma 相关 MCP server，如果存在则通过 MCP 获取设计稿内容。

#### 级别2 - WebFetch 抓取

如果无 MCP 服务或 MCP 调用失败，尝试通过 WebFetch 工具直接抓取链接内容：

```
使用 WebFetch 工具，传入用户提供的 Lark/Figma 链接
注意：仅对公开可访问的链接有效，需要文档设置了公开分享
```

#### 级别3 - 手动输入

如果以上方式均失败，引导用户：

```
请将以下文档内容粘贴到对话中：
1. 需求文档的完整内容（包括标题、功能描述、验收标准等）
2. 技术文档的完整内容（包括接口设计、数据模型、改动说明等）
3. 设计稿的关键截图描述（如有）
```

### Step 3: 深度解析文档

对获取到的文档进行结构化分析，提取以下维度：

#### 3.1 功能点分析

从需求文档中提取每个功能点：
- **功能名称**: 简明标题
- **功能描述**: 详细说明该功能做什么
- **优先级**: P0(必须)/P1(重要)/P2(一般)/P3(低)
- **验收标准**: 该功能通过的判定条件
- **影响范围**: 涉及哪些模块和服务

#### 3.2 技术改动分析

从技术文档中提取：
- **接口变更**: 新增/修改/废弃的API，包含请求参数和返回结构
- **数据模型变更**: 数据库表/字段变更
- **逻辑变更**: 业务逻辑的改动描述
- **依赖变更**: 新增/升级的依赖和服务

**特别关注：AI Agent 接口信息**

在分析技术文档时，重点检查是否包含被测 AI Agent 的对外接口信息（endpoint、请求格式、认证方式等）。如果发现，在 `tech_changes` 中添加 `type: "target_api"` 的条目，并尽可能完整提取接口详情。如果文档中未提及目标接口，在输出的 `api_discovery` 字段中标记为 `not_found`，后续流程会主动向用户收集。

#### 3.3 设计规格分析（如有Figma）

- **UI元素**: 新增/修改的界面组件
- **交互流程**: 用户操作的完整路径
- **视觉规范**: 色彩、字体、间距等设计规范

#### 3.4 约束条件提取

- **性能要求**: 响应时间、并发量、资源限制
- **兼容性要求**: 浏览器、设备、版本兼容
- **安全要求**: 权限控制、数据加密、合规要求

### Step 4: 输出需求分析报告

以 JSON 结构输出（注意用代码块包裹便于下游 skill 消费）：

同时将 JSON 写入产物目录：`test_artifacts/{project_name}_{timestamp}/01_requirement_analysis.json`

```json
{
  "project_name": "需求文档的真实标题（必须从飞书文档标题提取，如「搜索意图识别小模型方案」而非技术路径名 search_summary_crypto。此名称用于产物目录命名和飞书消息中的项目显示）",
  "analysis_date": "YYYY-MM-DD",
  "requirement_source": {
    "requirement_doc": "链接或来源说明",
    "technical_doc": "链接或来源说明",
    "design_doc": "链接或来源说明（如有）"
  },
  "features": [
    {
      "feature_id": "F001",
      "name": "功能名称",
      "description": "功能详细描述",
      "priority": "P0",
      "acceptance_criteria": ["验收标准1", "验收标准2"],
      "affected_modules": ["模块A", "模块B"],
      "user_stories": ["作为XX用户，我希望XX，以便XX"]
    }
  ],
  "tech_changes": [
    {
      "change_id": "TC001",
      "type": "api_change|model_change|logic_change|dependency_change",
      "description": "改动描述",
      "details": {
        "endpoint": "/api/xxx",
        "method": "POST",
        "request_params": {},
        "response_format": {}
      },
      "related_features": ["F001"]
    }
  ],
  "design_specs": [
    {
      "spec_id": "DS001",
      "ui_elements": ["元素描述"],
      "interaction_flow": "交互流程描述",
      "visual_rules": "视觉规范"
    }
  ],
  "api_discovery": {
    "status": "found|not_found",
    "target_api": {
      "base_url": "从文档中提取的 API 地址（如有）",
      "method": "POST",
      "headers": {},
      "body_template": {},
      "response_text_path": "响应中回答内容的字段路径（如有）"
    },
    "note": "如果 status 为 not_found，说明文档中未包含被测接口信息，需在 Step 6 前向用户收集"
  },
  "constraints": {
    "performance": ["响应时间<200ms", "支持100并发"],
    "compatibility": ["Chrome 90+", "Safari 14+"],
    "security": ["需要登录态", "数据脱敏"]
  },
  "summary": "一段话概括本次需求的核心内容和影响范围"
}
```

### Step 5: 质量自检

输出报告前检查：
- [ ] 所有功能点都有明确的验收标准
- [ ] 技术改动与功能点有明确的关联关系
- [ ] 约束条件完整（性能/兼容/安全至少各一条）
- [ ] JSON 结构合法且字段完整
- [ ] summary 能让不了解需求的人快速理解改动范围
- [ ] JSON 文件已写入产物目录

## 注意事项

- 如果需求文档和技术文档存在矛盾，在报告中明确标注并提示用户确认
- 对于模糊的需求描述，主动列出可能的理解方式让用户选择
- 技术改动分析要尽量精确到具体的接口和字段级别
- 输出的 JSON 必须用 ```json 代码块包裹，确保后续 skill 可以直接解析
- Feishu-MCP 参考项目: https://github.com/cso1z/Feishu-MCP

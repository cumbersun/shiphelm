---
name: lark-wiki-uploader
description: Uploads local Markdown docs to Feishu Lark Wiki spaces using docx APIs and existing helper scripts. Use when the user asks to “上传/同步文档到飞书/Lark 知识库”、“放到某个 PRD 目录下”或类似表述。
---

# Lark 知识库上传助手

## 适用场景

当用户说「把这些 PRD/Skill/设计文档上传到飞书/Lark 知识库某个目录下」或「同步本地 md 到知识库」，优先使用本 Skill。

**典型触发语句**（含同义表达）：

- 「把 X PRD 上传到飞书知识库里」
- 「把这几篇 Skill 文档放到 `XXX PRD` 目录下面」
- 「同步本地 Markdown 到 Lark Wiki」

本 Skill 假设：

- 项目根目录为本仓库根（包含 `.cursor/` 与 `lark-wiki-nodes-mcp/` 的那一层）
- Feishu 知识库空间 ID 已固定在辅助脚本中（当前为 `7513777773899415585`）
- 已完成一次授权，且 `~/.config/lark-wiki-nodes/user-token.json` 存在（若失效，脚本会尝试用 refresh_token 自动刷新，否则根据 README 提示用户重新授权）

## 总体思路

1. 在 `lark-wiki-nodes-mcp/` 目录下（相对项目根），复用现有 Node.js 脚本（`create-hodler-ai-wiki.mjs` / 其他上传脚本）。
2. 脚本内部负责：
   - 调用 Feishu docx API 创建空文档；
   - 将 Markdown 转成 Feishu Docx Block：
     - `#`〜`#########` → 对应 `heading1`～`heading9` 块；
     - `-` / `*` 开头行 → `bullet` 无序列表块；
     - `1.` / `1)` 开头行 → `ordered` 有序列表块；
     - 其他行 → `text` 段落块；
   - 调用 `wiki/v2/spaces/{space_id}/nodes/move_docs_to_wiki` 移动到指定父节点。
3. 通过 `list-nodes.mjs` 查出目标父级目录的 `node_token`，然后执行上传脚本。

> 注意：目前已对 Markdown→Block 做了结构化映射，飞书文档内会使用真正的「标题块」「列表块」，而不是简单加粗文本，提升可读性。

## 使用步骤

### 1. 定位项目与辅助脚本

所有与知识库交互的脚本位于：

- `lark-wiki-nodes-mcp/`

关键脚本：

- `list-nodes.mjs`：列出空间根或指定父节点下的子节点；
- `create-hodler-ai-wiki.mjs`：示例脚本，将 HODLer Airdrop 相关 4 篇 Markdown 上传到 `HODLer Airdrop PRD` 下；
- 其他可新增脚本：如通用 `create-wiki-from-md.mjs`，可按本 Skill 的模式扩展。

### 2. 获取目标父级 node_token

当用户指定「父级目录名」而不是直接给 `node_token` 时，按以下步骤操作：

1. 进入脚本目录：
   ```bash
   cd lark-wiki-nodes-mcp
   ```
2. 列出空间根节点，找到一级目录（如「主站产品文档」「Cursor智库」等）：
   ```bash
   node list-nodes.mjs
   ```
3. 若目标目录在某一级目录之下（例如「HODLer Airdrop PRD」在「主站产品文档」下）：
   - 先在上一步输出中找到上层目录的 `node_token`；
   - 再执行：
     ```bash
     node list-nodes.mjs <上层目录的node_token>
     ```
   - 在输出中找到用户指定的目标目录（如「HODLer Airdrop PRD」）的 `node_token`。

将该 `node_token` 记为 `PARENT_NODE_TOKEN`，后续用于上传脚本的 `--parent` 参数。

### 3. 基于现有脚本上传 Markdown

#### 3.1 HODLer Airdrop 场景（已封装脚本）

当用户要把下列 4 篇文档上传到「HODLer Airdrop PRD」下时，直接使用现成脚本：

- `test/HODLer-Airdrop-接入-AI-Chatbot-PRD.md`
- `test/HODLer-Airdrop-Skill.md`
- `test/打新内部意图裁决-Skill.md`
- `test/HODLer-Airdrop-AI-Chatbot-Figma-Make-设计说明书.md`

操作步骤：

```bash
cd lark-wiki-nodes-mcp
node list-nodes.mjs             # 找到「主站产品文档」的 node_token
node list-nodes.mjs <主站产品文档的node_token>  # 找到「HODLer Airdrop PRD」的 node_token

node create-hodler-ai-wiki.mjs --parent=<HODLer Airdrop PRD 的 node_token>
```

脚本会自动从工作区根目录下的 `test/` 读取上述 4 个 Markdown 文件，按改进后的 Markdown→Block 规则写入文档并移动到目标目录。

#### 3.2 其他任意父级目录 / 任意 Markdown 文件

当用户提出新的目录与文件组合（例如「把 Booster 的 PRD 和设计稿放到 `Booster PRD` 目录下」）时，推荐做法：

1. **复用转换与上传逻辑**  
   在 `lark-wiki-nodes-mcp` 中新建一个通用脚本（可以参考并复制 `create-hodler-ai-wiki.mjs`）：
   - 接收参数：
     - `--parent=<目标 node_token>`（必选）
     - `--files=path1,path2,...`（相对或绝对路径，逗号分隔）
   - 逻辑复用：
     - `loadJson`、`refreshUserToken`、`loadToken`、`saveToken`
     - 改进版 `markdownToBlocks`（支持 heading / bullet / ordered）
     - `createDocx` / `getDocumentBlocks` / `createBlockChildren` / `moveDocToWiki`
   - 对 `--files` 中每个路径：
     - 读取 Markdown；
     - 创建 docx，标题使用文件名（去扩展名）；
     - 写入 blocks；
     - 移动到 `--parent` 指定的目录下。

2. **由本 Skill 驱动创建/调用脚本**  
   当 Skill 判断当前需求超出了现有脚本（例如文件是新的路径、父级目录不同），它应：
   - 自动在 `lark-wiki-nodes-mcp/` 下创建或更新通用脚本；
   - 使用上文的「获取目标父级 node_token」步骤拿到 `--parent`；
   - 构造 `--files` 参数（基于用户给出的路径，如 `test/Booster-App-PRD.md` 等）；
   - 使用 Shell 工具执行脚本。

3. **避免重复实现 Markdown 解析**  
   任何新脚本应直接复制当前项目中已存在的 `markdownToBlocks` 实现，以保持：
   - 标题 → `heading1`～`heading9`
   - `-` / `*` → `bullet`
   - `1.` / `1)` → `ordered`
   - 其他 → `text`

### 4. 处理 token 过期

当执行 `list-nodes.mjs` 或上传脚本报「Authentication token expired」或包含 `expired`/`99991663`/`99991664` 时：

1. 先检查 `lark-wiki-nodes-mcp/config.json` 中是否有 `app_id` / `app_secret`；
2. 若脚本已内置 refresh 逻辑（如 `list-nodes.mjs`、`create-hodler-ai-wiki.mjs`），会自动用 `refresh_token` 刷新并重试；
3. 若 `config.json` 缺失或 `refresh_token` 不存在/无效：
   - 按 `lark-wiki-nodes-mcp/README.md` 引导用户执行一次授权：
     ```bash
     cd lark-wiki-nodes-mcp
     LARK_APP_ID=<你的AppID> LARK_APP_SECRET=<你的AppSecret> node auth.mjs
     ```
   - 授权成功后，再重新执行 list / 上传脚本。

## 示例对话（给未来 Agent 参考）

- 用户：「把 HODLer Airdrop 接入 AI 的这几篇文档都上传到 Lark 知识库，父级是 HODLer Airdrop PRD。」  
  - 行为：
    1. 用 `list-nodes.mjs` 找到「主站产品文档」→「HODLer Airdrop PRD」的 `node_token`；
    2. 执行 `create-hodler-ai-wiki.mjs --parent=<该 node_token>`；
    3. 告知用户已生成 4 篇带标题/列表结构的文档，并位于指定目录。

- 用户：「以后 Booster / CandyDrop 的 PRD 也想这样上传，帮我弄一下。」  
  - 行为：
    1. 在 `lark-wiki-nodes-mcp` 下创建通用脚本 `create-wiki-from-md.mjs`（按本 Skill 指南实现）；
    2. 用 `list-nodes.mjs` 找到 `Booster PRD` 或其他指定目录的 `node_token`；
    3. 执行：  
       `node create-wiki-from-md.mjs --parent=<node_token> --files="test/Booster-App-PRD.md,test/Booster-Admin-原型说明.md"`；
    4. 返回上传结果（document_id 列表）与所在目录。


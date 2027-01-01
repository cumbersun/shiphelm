# GitHub Issue + Cloudflare Worker + Instabox 自动化接入指南

本指南记录如何将 **GitHub Issue**、**Cloudflare Worker**（基于 `instabox-keepalive` 增量改造）、**Instabox Free 开发机** 与 **MultiCA** 打通为完整的自动化派单与保活闭环，并逐条整理了配置过程中的关键原理问答、精确操作路径与排障手册。

文档分工地图（渐进式阅读）：
- **机器底座（Docker / PostgreSQL / Redis / Playwright）**：[Instabox 开发环境搭建手册](../instabox-dev-setup.md)
- **云端触发与保活桥接（本文）**：GitHub Issue 模板/标签/Webhook + Cloudflare Worker 验签转发与保活
- **MultiCA Agent 职责、模块规则与流转规范**：[MultiCA 自动化工作流](multica-workflow.md)

---

## 1. 整体自动化拓扑

```mermaid
flowchart LR
  U["开发者创建任务卡 (Issue 模板)"] -->|"确认后手动贴 task-todo"| GH["GitHub Issues Webhook"]
  GH -->|"POST /webhook/github + X-Hub-Signature-256"| CF["Cloudflare Worker (instabox-keepalive 改造版)"]
  CF -->|"1. 验签 + 仅放行 labeled=task-todo"| FILTER["过滤非 task-todo 事件 (返回 200 ignored)"]
  CF -->|"2. 后台续租/唤醒 (关闭主动轮转)"| IB["Instabox Free (multica-daemon systemd 自启)"]
  CF -->|"3. 透传 Webhook"| MC["MultiCA Autopilot (ShipHelm GitHub Dispatcher)"]
  CF -->|"Cron */5: 续租 + 8h前主动轮转 + 每15m积压巡检"| IB
  MC -->|"查 agent tasks 活跃 Run + 恢复异常 Run + 去重派单"| WK["ShipHelm Worker (Antigravity, <=2)"]
  WK -->|"推分支建 PR (Refs #N) -> 移至 in_review"| VF["ShipHelm Verifier (Codex, <=1)"]
  VF -->|"gh pr view/diff/checks 审验 (不切分支)"| DEC{"结果"}
  DEC -->|"PASS"| UAT["MultiCA 停留 in_review + GitHub 切 task-reviewing (人类 dev 验收)"]
  DEC -->|"REJECT (N<=3)"| WK
  DEC -->|"超过 3 次 / 阻塞"| BLK["MultiCA blocked + GitHub task-blocked (人工介入)"]
```

---

## 2. 为什么 GitHub Webhook 建议经过 Cloudflare Worker？（直连 vs 网关）

GitHub **并非必须**经过 Cloudflare Worker 才能连到 MultiCA，但结合 Instabox Free 机器的特性，走 Cloudflare Worker 明显更稳更安全：

| 对比维度 | 方案 A：GitHub 直连 MultiCA | 方案 B：GitHub → Cloudflare Worker → Instabox + MultiCA（推荐） |
| --- | --- | --- |
| **唤醒休眠中的 Instabox** | 不能。Free 机空闲 30 分钟休眠后 daemon 离线，Run 会一直干等 | **能**。Worker 既靠 Cron 持续保活 + 8 小时前主动轮转避开冷却，又在收到 `task-todo` 时异步确保机器在线 |
| **GitHub 签名校验** | 无。当前 MultiCA generic webhook 无 `X-Hub-Signature-256` 验签，纯靠 URL Token 保密 | **有**。Worker 校验 `X-Hub-Signature-256` HMAC 签名，防止 URL 泄露被伪造调用烧 Codex Token |
| **防自激循环** | 依赖 MultiCA `event_filters` | **双保险**：Worker 入口先拦截所有非 `labeled == task-todo` 事件，MultiCA 侧再二次过滤 |
| **防队列饥饿 & 捞起崩溃 Run** | 无。Worker 满载时跳过的新单、或轮转/休眠中断的 Run 不会自动重推 | **有**。Worker 的免费 Cron 每 15 分钟轻量查 GitHub 是否有积压 `task-todo`，或在机器刚恢复后推一次 Dispatcher（零待办时不调 MultiCA、零 Codex Token 消耗） |

---

## 3. GitHub 侧配置步骤

### 3.1 创建 6 个流程标签（互斥阶段 + 里程碑）

在仓库中确保以下 6 个标签存在（可用 `gh label create --force` 批量创建）：
- **互斥执行阶段标签（任一时刻仅保留一个）**：`task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked`、`task-failed`
- **独立里程碑标签**：`wbs-done`（dev 验收通过后添加并关闭 Issue）

### 3.2 配置标准化任务卡 Issue 模板

仓库已配置：
- [.github/ISSUE_TEMPLATE/agent-task.yml](../../.github/ISSUE_TEMPLATE/agent-task.yml)：对齐 [AGENTS.md](../../AGENTS.md#33-任务卡必备字段) 必备字段与泳道/模块下拉选项；
- [.github/ISSUE_TEMPLATE/config.yml](../../.github/ISSUE_TEMPLATE/config.yml)：开启 `blank_issues_enabled: true`，保留普通讨论类空白 Issue 入口。

> [!IMPORTANT]
> **为什么模板默认不自动添加 `task-todo` 标签？**
> 1. 防止草稿或验收条件未补全的 Issue 刚创建就被立即派单、反复被 Dispatcher 打回；
> 2. 人工确认任务卡完备后再手动贴上 `task-todo`，能保证 GitHub 稳定触发 `action: "labeled"` 且 `label.name == "task-todo"`，与 Worker 和 MultiCA 的过滤规则 100% 精准匹配。

---

## 4. Cloudflare Worker 配置（基于 `instabox-keepalive` 增量改造）

本方案基于开源项目 `pingmike2/instabox-keepalive`（`worker/worker.js`）做最小无侵入改造，完整保留其原有保活、自动唤醒与 8 小时前主动轮转能力。

### 4.1 修改 `worker.js` 的 2 处精确改动

#### 改动 1：修改 `export default`（约第 989–1005 行）

搜索 `export default {`，找到下面这段原文：

```js
export default {
  async scheduled(_event, env) {
    const out = await keepalive(cfg(env));
    if (out.ok) console.log("instabox-keepalive:", JSON.stringify(out));
    else console.error("instabox-keepalive:", JSON.stringify(out));
  },

  async fetch(request, env) {
    const c = cfg(env);
    const url = new URL(request.url);
    const asText = url.searchParams.get("format") === "text";
    if (env.TOKEN && url.searchParams.get("token") !== env.TOKEN) {
      return reply({ ok: false, error: "token 不对" }, 401, asText);
    }

    const route = url.pathname.replace(/\/+$/, "") || "/";
```

精确替换为（**注意：`const route = ...` 只保留上面这一行，不要在下面重复声明**；后面的 `const account = ...` 与原有 `/`, `/accounts`, `/status`, `/log`, `/release` 路由保持不变）：

```js
export default {
  async scheduled(_event, env) {
    const c = cfg(env);
    const out = await keepalive(c);
    if (out.ok) console.log("instabox-keepalive:", JSON.stringify(out));
    else console.error("instabox-keepalive:", JSON.stringify(out));

    // 防队列饥饿 + 机器恢复后捞起异常中断 Run（内部自带 try/catch，绝不影响保活）
    await maybeSweepBacklog(env, out);
  },

  async fetch(request, env, ctx) {
    const c = cfg(env);
    const url = new URL(request.url);
    const route = url.pathname.replace(/\/+$/, "") || "/";

    // GitHub Webhook 专用入口：必须放在 env.TOKEN 校验之前（走 X-Hub-Signature-256 验签）
    if (route === "/webhook/github") {
      return handleGitHubWebhook(request, env, c, ctx);
    }

    const asText = url.searchParams.get("format") === "text";
    if (env.TOKEN && url.searchParams.get("token") !== env.TOKEN) {
      return reply({ ok: false, error: "token 不对" }, 401, asText);
    }
```

#### 改动 2：在 `worker.js` 文件最末尾（`function reply(...)` 结束大括号之后）追加 3 个函数

```js
// ── ShipHelm: GitHub Webhook 验签转发 + 防队列饥饿巡检 ────────────────────

async function verifyGitHubSig(secret, rawBody, sigHeader) {
  if (!secret || !sigHeader || !sigHeader.startsWith("sha256=")) return false;
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey(
    "raw",
    enc.encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const mac = await crypto.subtle.sign("HMAC", key, enc.encode(rawBody));
  const expected =
    "sha256=" + [...new Uint8Array(mac)].map((b) => b.toString(16).padStart(2, "0")).join("");
  if (expected.length !== sigHeader.length) return false;
  let diff = 0;
  for (let i = 0; i < expected.length; i++) {
    diff |= expected.charCodeAt(i) ^ sigHeader.charCodeAt(i);
  }
  return diff === 0;
}

async function handleGitHubWebhook(request, env, c, ctx) {
  if (request.method !== "POST") {
    return new Response(JSON.stringify({ ok: false, error: "Method Not Allowed" }), {
      status: 405,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }
  if (!env.GH_WEBHOOK_SECRET || !env.MULTICA_WEBHOOK_URL) {
    return new Response(JSON.stringify({ ok: false, error: "Webhook bridge not configured" }), {
      status: 503,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }

  const raw = await request.text();
  const sig = request.headers.get("X-Hub-Signature-256") || "";
  if (!(await verifyGitHubSig(env.GH_WEBHOOK_SECRET, raw, sig))) {
    return new Response(JSON.stringify({ ok: false, error: "Invalid signature" }), {
      status: 401,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }

  const event = request.headers.get("X-GitHub-Event") || "";
  if (event === "ping") {
    return new Response(JSON.stringify({ ok: true, pong: true }), {
      status: 200,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }

  let payload;
  try {
    payload = JSON.parse(raw);
  } catch {
    return new Response(JSON.stringify({ ok: false, error: "Invalid JSON" }), {
      status: 400,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }

  // 严格只放行贴上 task-todo 标签的事件（杜绝状态切换自激循环）
  if (event !== "issues" || payload.action !== "labeled" || payload.label?.name !== "task-todo") {
    return new Response(JSON.stringify({ ok: true, ignored: true, event, action: payload.action }), {
      status: 200,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }

  // 异步确保 Instabox 在线；显式关闭 cycle，防止刚派单时把机器轮转挂起
  const wakeOnlyCfg = {
    ...c,
    accounts: (c.accounts || []).map((a) => ({ ...a, cycle: false })),
  };
  const wakePromise = keepalive(wakeOnlyCfg).catch((err) =>
    console.error("webhook wake keepalive err:", err),
  );
  if (ctx && typeof ctx.waitUntil === "function") ctx.waitUntil(wakePromise);

  try {
    const res = await fetch(env.MULTICA_WEBHOOK_URL, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-GitHub-Event": "issues",
      },
      body: raw,
    });
    const text = await res.text();
    return new Response(text || JSON.stringify({ ok: res.ok }), {
      status: res.status,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  } catch (err) {
    console.error("forward to multica failed:", err);
    return new Response(JSON.stringify({ ok: false, error: "Forward to MultiCA failed" }), {
      status: 502,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }
}

async function maybeSweepBacklog(env, keepaliveOut) {
  try {
    if (!env.MULTICA_WEBHOOK_URL || !env.GH_REPO) return;

    // 仅在机器真正恢复到 running（排除 held: true 停机等待态）时视为刚恢复
    const justRecovered = (keepaliveOut?.machines || []).some(
      (m) => m.ok && !m.held && (m.cycled || m.resumed),
    );
    const minute = new Date().getUTCMinutes();
    if (!justRecovered && minute % 15 !== 0) return;

    let shouldTrigger = justRecovered;
    if (!shouldTrigger) {
      const headers = {
        Accept: "application/vnd.github+json",
        "User-Agent": "instabox-keepalive-shiphelm",
      };
      if (env.GH_TOKEN) headers.Authorization = `Bearer ${env.GH_TOKEN}`;
      const r = await fetch(
        `https://api.github.com/repos/${env.GH_REPO}/issues?labels=task-todo&state=open&per_page=1`,
        { headers },
      );
      if (!r.ok) {
        console.error("shiphelm backlog check failed:", r.status);
        return;
      }
      const issues = await r.json();
      shouldTrigger = Array.isArray(issues) && issues.length > 0;
    }

    if (!shouldTrigger) return;

    const res = await fetch(env.MULTICA_WEBHOOK_URL, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-GitHub-Event": "issues",
      },
      body: JSON.stringify({
        action: "labeled",
        label: { name: "task-todo" },
        source: justRecovered ? "instabox-recovered" : "backlog-sweep",
      }),
    });
    console.log("shiphelm multica sweep:", res.status, justRecovered ? "recovered" : "backlog");
  } catch (err) {
    console.error("shiphelm maybeSweepBacklog error:", err);
  }
}
```

### 4.2 变量与机密配置路径（网页端 vs `wrangler.toml`）

- **方式 A：Cloudflare 网页控制台（推荐，无需 `wrangler.toml`）**
  1. 登录 Cloudflare Dashboard → 左侧 **Compute (Workers) → Workers & Pages**（中文：**计算 (Workers) → Workers 和 Pages**）→ 点开你的保活 Worker；
  2. 改代码：右上角 **Edit code（编辑代码）** 粘贴 `worker.js` → 点 **Deploy（部署）**；
  3. 配变量：顶部 **Settings（设置）→ Variables and Secrets（变量和机密）→ Add（添加）**，录入下表全部项并点 **Deploy**；
  4. 核对定时：顶部 **Settings → Trigger Events（触发事件）** 确认保留 `*/5 * * * *`。
- **方式 B：本地 CLI / Git 仓库部署**
  - 配置文件路径为 `instabox-keepalive` 仓库中的 **`worker/wrangler.toml`**（与 `worker/worker.js` 同目录）；
  - 仅非敏感变量（如 `GH_REPO = "cumbersun/shiphelm"`）写入 `[vars]`；所有 Secret 必须用 `npx wrangler secret put <NAME>` 或网页端录入，**严禁写入 `wrangler.toml`**。

#### 完整环境变量核对表（共 9 项）

| 变量名 | Type | 示例 / 获取方式 | 用途 |
| --- | --- | --- | --- |
| `INSTABOX_API_KEY` | **Secret** | Instabox Dashboard → API keys | 保活续租与唤醒 |
| `INSTABOX_AUTO_RESUME` | **Variable** | `1` | 409 挂起时自动唤醒 |
| `INSTABOX_LEASE_TTL` | **Variable** | `900` | 活动租约 TTL（须大于 5 分钟 Cron） |
| `INSTABOX_MACHINE` | **Variable** | 留空或机器名 | 留空 = 保活该 key 名下全部机器 |
| `TOKEN` | **Secret** | 自定义随机字符串 | 保护 `/status`、`/log` 等手动管理接口 |
| `GH_WEBHOOK_SECRET` | **Secret** | `openssl rand -hex 32` 生成 | GitHub Webhook HMAC 验签（两边一致） |
| `MULTICA_WEBHOOK_URL` | **Secret** | 本机执行 `multica autopilot get <id> --show-secrets` 读取 `triggers[].webhook_url` | 转发目标（切勿写入仓库或日志） |
| `GH_REPO` | **Variable** | `cumbersun/shiphelm` | 15 分钟积压巡检目标仓库 |
| `GH_TOKEN` | **Secret** | 见下方第 4.3 节（私有仓库必填） | 仅 `Issues: Read-only` 最小权限 PAT |

> 未显式填写的 `INSTABOX_CYCLE` 默认开启，默认按 `Asia/Shanghai` 时区在 `01:30 / 08:00 / 13:00 / 19:00` 主动执行短暂 `suspend → resume` 轮转，规避 8 小时硬冷却。

### 4.3 `GH_TOKEN` 获取步骤（Fine-grained PAT 最小权限）

私有仓库开启 `GH_REPO` 巡检时必须配置 `GH_TOKEN`（否则 GitHub API 返回 `404`）：

1. 登录 GitHub → 点击右上角**头像 → Settings**；
2. 左侧菜单拉到底部 → **Developer settings → Personal access tokens → Fine-grained tokens**（直达 `https://github.com/settings/personal-access-tokens/new`）；
3. 点击 **Generate new token**：
   - **Token name**：如 `shiphelm-cf-worker-issues-read`
   - **Expiration**：选择有效期（如 90 days，到期前轮换）
   - **Repository access**：选 **Only select repositories** → 仅勾选目标仓库（如 `cumbersun/shiphelm`）
   - **Permissions → Repository permissions**：找到 **Issues** → 选 **`Read-only`**（`Metadata` 会自动只读，其余全部保持 `No access`）
4. 点击 **Generate token**，立刻复制 `github_pat_...` 填进 Cloudflare Worker 的 `GH_TOKEN`（类型选 **Secret**）并 **Deploy**。

---

## 5. GitHub Webhook 挂钩与全链路验收

1. **先做未签名拦截自测**：
   ```bash
   curl -i -X POST "https://<你的-worker-域名>/webhook/github" \
     -H "Content-Type: application/json" \
     -d '{"action":"labeled"}'
   ```
   预期返回 **`HTTP 401`**（`Invalid signature`），不能返回 `503` 或 `200`。
2. **在 GitHub 仓库添加 Webhook**：
   - 打开仓库 **Settings → Webhooks → Add webhook**：
     - **Payload URL**：`https://<你的-worker-域名>/webhook/github`
     - **Content type**：`application/json`
     - **Secret**：与 Cloudflare Worker 的 `GH_WEBHOOK_SECRET` 完全一致
     - **Which events**：选择 **Let me select individual events** → **取消勾选 `Pushes`，仅勾选 `Issues`**
   - 点击保存后进入 **Recent Deliveries**，确认首条 `ping` 返回 **`200`**（`{"ok":true,"pong":true}`）。
3. **端到端试跑验证**：
   - 使用 `Agent Task (MultiCA)` 模板创建一个最小任务 Issue（此时无 `task-todo`，Worker 收到 `opened` 返回 `200 ignored`，不触发派单）；
   - 手动为该 Issue 添加 `task-todo` 标签；
   - 预期几秒内：GitHub Webhook 投递 `200 OK` → MultiCA `ShipHelm GitHub Dispatcher` 运行完成 → GitHub 标签切为 `task-agent-doing` → MultiCA 自动创建 `SH-*` Issue 进入 `in_progress` 并派给 `ShipHelm Worker`。

---

## 6. Codex / Antigravity 5h 额度耗尽自动恢复（0-Token 本机守护）

### 6.1 为什么必须跑在本机 `systemd --user timer`，而非 MultiCA Autopilot？

- **MultiCA Autopilot 必须绑定 LLM Agent**：如果用来救火的定时 Autopilot 绑在 Codex 上，Codex 5h 额度耗尽时**它自己也无法启动（死锁）**；而且每 5~10 分钟拉起 LLM 空转巡检会持续白烧 5h 额度。
- **本机 `systemd --user timer` 零 Token、永不死锁**：与 `multica-gc.timer` 同款机制（用户已开 `Linger=yes`，配合 Cloudflare Worker `instabox-keepalive` 长期在线），纯 Python 脚本调本地 `multica` CLI，**0 Token 消耗**，即使 Codex 与 Antigravity 同时耗尽也能稳态守望，重置后自动拉起。

### 6.2 恢复时如何精准定位要恢复的 Issue、Run 与 Dispatcher？

脚本 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 无需人工登记，每 5 分钟通过 MultiCA 结构化 JSON 与持久化状态文件 `/data/home/.local/state/multica-quota-recover.json` 完成精准定位：

1. **筛选候选 Issue**：通过 `multica issue list --project <id> --limit 100 --offset <N> --output json` 分页拉齐非关闭工单，仅检查 `in_progress`（Worker 中断）与 `in_review`（Verifier 中断）状态的 Issue。
2. **排除运行中与已 PASS 待人工验收**：
   - `multica issue runs <id> --active --output json` 非空 → 跳过；
   - 处于 `in_review` 且最新 Worker 交接后已有 `VERIFIER_RESULT: PASS` → 跳过。
3. **识别 5h 额度耗尽的精确 Run 与 Provider**：读取 `multica issue runs <id> --output json` 的最新一条 `runs[0]`，检查 `status == "failed"` 且命中 `failure_reason == "agent_error.provider_capacity_or_rate_limit"`（或 `error` 匹配 `429` / `rate limit` / `usage limit` / `quota` / `resets in` / `try again in`）；从 `runs[0].id` 与 `runs[0].runtime_id` 精确得到要重跑的 `run_id` 与所属 Provider（`antigravity` / `codex`）。
4. **重置时间解析 + 金丝雀逐个放行 + 断点续跑**：
   - 优先从 `error` 文本解析重置时间（加 2 分钟缓冲），无明确时间则按阶梯退避（`30m → 60m → 60m`）；
   - 同一个 Provider 下多个 Issue 同时限流时，按 `first_seen_at` 先来后到，到点后**每轮只先放行队首 1 个金丝雀 Issue**（避免多任务同时撞 429）；
   - 恢复命令采用 **`multica issue rerun-task <run-id>`（不加 `--fresh`）**，直接复用原 worktree 与断点 session 续跑（仅在原目录丢失时自动回退 `--fresh`）；
   - **独立计数**：额度耗尽**不计入** 3 次审验打回上限，也**不计入** 1 次崩溃重试上限；仅当连续超过 **6 小时**仍无法恢复时，才置 `blocked` 并同步关联 GitHub Issue 为 `task-blocked` 转人工。
5. **覆盖 Dispatcher 自身限流**：同步检查 `ShipHelm GitHub Dispatcher` 的 `multica autopilot runs`；若最新 Run 因额度耗尽失败且 GitHub 存在开放 `task-todo`，在冷却退避结束后自动执行 `multica autopilot trigger`。
6. **双边完结状态零漂移同步**：每轮顺手检查未关闭的 MultiCA Issue，若其关联的 GitHub Issue 已被关闭或标记 `wbs-done`，自动同步把 MultiCA 置为 `done`（或 `cancelled`）并把网页端直接关单残留的 `task-reviewing` 归一化为 `wbs-done`。

### 6.3 批量 dev 验收与一键双边收单命令（`shiphelm-uat`）

本机提供 0-Token 批验收单脚本 [scripts/shiphelm/uat.py](../../scripts/shiphelm/uat.py)（软链为 `~/.local/bin/shiphelm-uat`），配合“先看 PR 决策卡片合并进 `main` → 发布 `main` 到 dev 批量手测 → 一键批量收单”节奏使用：

```bash
# 1. 查看“已合入 main 待 dev 验收”与“Verifier 已过待合并 PR”分组清单
shiphelm-uat list

# 2. 汇总打印所有已合入 main 待验收任务的小白版 dev 验收步骤（从 PR 决策卡片自动提取）
shiphelm-uat guide

# 3. dev 全部验收通过 -> 一键批量收单（GitHub 去 task-reviewing、加 wbs-done、关 Issue + MultiCA 置 done）
shiphelm-uat close-merged

# 4. 若其中某一条（例如 #5）在 dev 测出问题：先排除它批量收掉其余，再单独打回给 Worker
shiphelm-uat close-merged --exclude 5
shiphelm-uat reject 5 "在 dev 点击保存按钮后返回 500，控制台报错 xxx"

# 5. 手动触发一次 GitHub 已关单 -> MultiCA done 状态对齐（每 5 分钟 timer 也会自动做）
shiphelm-uat sync-closed
```

### 6.4 确定性调度预检与幂等派单脚本（`dispatch.py`）

为避免 LLM 批量读取长正文触发 CLI 截断、漏读 `PLAN_SPEC` 评论或产生前置依赖口径抖动，本机提供 0-Token 确定性调度脚本 [scripts/shiphelm/dispatch.py](../../scripts/shiphelm/dispatch.py)（单元测试见 [scripts/shiphelm/test_dispatch.py](../../scripts/shiphelm/test_dispatch.py)，与 `uat.py` / `multica-quota-recover.py` 共用 [scripts/shiphelm/_multica_common.py](../../scripts/shiphelm/_multica_common.py)）：

```bash
# 1. 纯只读预检：输出可读摘要或精简结构化 JSON（绝不产生副作用）
python3 scripts/shiphelm/dispatch.py plan
python3 scripts/shiphelm/dispatch.py plan --json

# 2. 灰度演练：打印三步原子派单、孤儿恢复与标签对齐命令但不执行
python3 scripts/shiphelm/dispatch.py apply --dry-run

# 3. 正式幂等执行（受 /data/home/.local/state/shiphelm-dispatch.lock 排他锁保护）
python3 scripts/shiphelm/dispatch.py apply --json

# 4. 可审计地将未满足前置依赖的 Issue 标记为纯依赖阻塞（供后续自动恢复）
python3 scripts/shiphelm/dispatch.py block-deps <Issue编号> --dry-run
python3 scripts/shiphelm/dispatch.py block-deps <Issue编号> --json

# 5. 运行离线单元测试
python3 -m unittest discover -s scripts/shiphelm -p 'test_*.py' -v
```

- **Fail-Closed 排障**：若某 `task-todo` 候选在 `plan` 中显示 `hold_missing_header`，表示其最新 `PLAN_SPEC_VERSION` 评论（或无 `PLAN_SPEC` 时的正文）缺少必填的 `DEPENDS_ON:` / `SHARED_LOCKS:` 结构化头；补齐后再重跑即可，脚本不会脑补“无前置依赖”也不会误标 `task-blocked`。
- **纯依赖 `task-blocked` 自动恢复**：`dispatch.py plan` 会同时只读评估 `task-blocked` 工单，在 `unblock_actions` / `blocked_candidates` 中给出证据与拒绝原因；仅当 `DEPENDENCY_BLOCK_RECORD: v1`（由 `block-deps` 写入）精确匹配当前 `BLOCK_EVENT_ID` 与现行 `PLAN_SPEC`、无人工/安全等其他阻塞、无活跃 Run 且全部依赖满足 `merged` / `accepted` 门槛时，`apply` 才会在重读核验后按 `MultiCA todo --no-start → GitHub task-todo` 幂等恢复到待派单队列（不直接启动 Worker）。
- **互斥分工**：5h 额度/429 失败由本机 `multica-quota-recover.timer` 独占处理，`dispatch.py` 自动跳过（`defer_quota_recover`）；非额度崩溃/超时孤儿由 `dispatch.py` 恢复。

### 6.5 `multica-quota-recover` 定时守护部署与验证

```bash
# 1. 手动 dry-run 验证脚本（0 Token，只读不触发）
python3 /data/home/shiphelm/scripts/shiphelm/multica-quota-recover.py --dry-run

# 2. 注册用户级 systemd service + timer（每 5 分钟执行一次）
cat >~/.config/systemd/user/multica-quota-recover.service <<'EOF'
[Unit]
Description=Multica 5h quota exhaustion 0-token recovery watcher
After=multica-daemon.service

[Service]
Type=oneshot
Environment="PATH=/data/home/.local/bin:/usr/local/bin:/usr/bin:/bin"
ExecStart=/usr/bin/python3 /data/home/shiphelm/scripts/shiphelm/multica-quota-recover.py --project ShipHelm --autopilot "ShipHelm GitHub Dispatcher" --repo cumbersun/shiphelm
EOF

cat >~/.config/systemd/user/multica-quota-recover.timer <<'EOF'
[Unit]
Description=Run Multica 5h quota recovery watcher every 5 minutes

[Timer]
OnBootSec=3m
OnUnitActiveSec=5m
Persistent=true

[Install]
WantedBy=timers.target
EOF

systemctl --user daemon-reload
systemctl --user enable --now multica-quota-recover.timer
systemctl --user list-timers multica-quota-recover.timer --no-pager
```

---

### 6.6 PR 自动合并（AutoMerge）定时器部署与验证

为消除“Verifier 已 `VERIFIER_RESULT: PASS` 但无人合并 PR，导致下游 `DEPENDS_ON` 依赖链永久停在 `waiting_deps`”的断链，本机 0-Token 脚本 `scripts/shiphelm/automerge.py` 在严格门禁下自动执行 `gh pr merge <N> --merge --match-head-commit <sha>`，合并后触发 `dispatch.py apply` 解锁下游。完整门禁、降级与文书约定见 [MultiCA 自动化工作流 §4.1](../automation/multica-workflow.md#41-角色职责精简三角色)。本机已启用 `shiphelm-automerge.timer` 且 Verifier 卡片模板已补充 `VERIFIER_PR` / `VERIFIER_SHA` 字段：

```bash
# 0. 预检：脚本启动会先校验 gh auth status 与 multica daemon status，认证失效直接非 0 退出
# 1. 只读预检（0 副作用）：列出满足合并条件 / 待降级 / 被跳过的 PR（含 legacy_no_sha 原因）
python3 /data/home/shiphelm/scripts/shiphelm/automerge.py plan

# 2. 灰度演练
python3 /data/home/shiphelm/scripts/shiphelm/automerge.py apply --dry-run

# 3. 注册用户级 systemd service + timer（每 5 分钟执行一次，与 quota-recover 同款）
cat >~/.config/systemd/user/shiphelm-automerge.service <<'EOF'
[Unit]
Description=ShipHelm PR auto-merge gate after VERIFIER_RESULT PASS
After=multica-daemon.service

[Service]
Type=oneshot
Environment="PATH=/data/home/.local/bin:/usr/local/bin:/usr/bin:/bin"
ExecStart=/usr/bin/python3 /data/home/shiphelm/scripts/shiphelm/automerge.py apply --repo cumbersun/shiphelm
EOF

cat >~/.config/systemd/user/shiphelm-automerge.timer <<'EOF'
[Unit]
Description=Run ShipHelm PR auto-merge gate every 5 minutes

[Timer]
OnBootSec=4m
OnUnitActiveSec=5m
Persistent=true

[Install]
WantedBy=timers.target
EOF

systemctl --user daemon-reload
systemctl --user enable --now shiphelm-automerge.timer
systemctl --user list-timers shiphelm-automerge.timer --no-pager

# 4. 回滚/暂停（立即停止自动合并，不影响已合并 PR）
systemctl --user disable --now shiphelm-automerge.timer
```

- 认证预检：每轮先校验 `gh auth status` 与 `multica daemon status`，失败时非 0 退出并记录错误，不能静默当作“无待办”。
- 互斥：脚本内部使用 `/data/home/.local/state/shiphelm-automerge.lock` 排他锁；合并后调用 `dispatch.py apply` 时使用 `dispatch.py` 自己的 `shiphelm-dispatch.lock`，若返回 `{"skipped": true, ...}`（Webhook Dispatcher 正在运行）或异常，则保留 `~/.local/state/shiphelm-automerge.json` 中的待办并在下一轮重试，直到刷新成功才清除，避免合并后解锁动作丢失。
- 边界：只处理 `OPEN` + `base=main` + 非 draft + `mergeable == MERGEABLE` + 最新 PASS 卡片带 `VERIFIER_PR`/`VERIFIER_SHA` 且 `VERIFIER_SHA == headRefOid` 的 PR；`statusCheckRollup` 须至少有一条检查且无进行中项（不要求全绿）；`BEHIND` 不阻断，仅 `DIRTY` 或合并失败触发退回 Worker；缺新字段的历史 PASS 卡片（`legacy_no_sha`）一律跳过，继续由维护者人工合并。不碰 GitHub `task-reviewing → wbs-done` 人类验收闭环，不关闭 GitHub Issue。
- 联动：AutoMerge 合并后将关联 MultiCA 工单置 `done`（代码侧收口；同步失败保留待办重试，人工合并须另行同步）；`shiphelm-uat close-merged` 在 MultiCA 已 `done` 时会跳过其状态/评论写入，只完成 GitHub `wbs-done` 关单，人类 dev 验收记录以 GitHub Issue 为准（如需 MultiCA 侧 UAT 评论，后续在 `uat.py` 单独调整）。
- 节奏：`shiphelm-automerge.timer` 与 `multica-quota-recover.timer` 均为 5 分钟（`OnBootSec` 分别为 4m / 3m），两者互不依赖，可同时启用。

---

### 6.7 Lark 自动化通知部署

`scripts/shiphelm/lark-notify.py` 每 5 分钟只读巡检 GitHub 状态与 quota-recover 持久事件，并向 Lark 自定义机器人发送通知。Webhook URL 仅保存到本机 EnvironmentFile。

```bash
install -d -m 700 ~/.config/shiphelm ~/.config/systemd/user
install -m 600 /dev/null ~/.config/shiphelm/lark-notify.env
# 用本机编辑器设置 LARK_WEBHOOK_URL=https://...；不要把 URL 写入命令参数、shell 历史或仓库。

cat >~/.config/systemd/user/shiphelm-lark-notify.service <<'EOF'
[Unit]
Description=ShipHelm Lark automation notifications
After=network-online.target multica-daemon.service

[Service]
Type=oneshot
Environment="PATH=/data/home/.local/bin:/usr/local/bin:/usr/bin:/bin"
EnvironmentFile=%h/.config/shiphelm/lark-notify.env
Environment=SHIPHELM_LARK_DAILY_AT=09:00
Environment=SHIPHELM_LARK_TIMEZONE=UTC
ExecStart=/usr/bin/python3 /data/home/shiphelm/scripts/shiphelm/lark-notify.py
EOF

cat >~/.config/systemd/user/shiphelm-lark-notify.timer <<'EOF'
[Unit]
Description=Poll ShipHelm automation events for Lark notifications every 5 minutes

[Timer]
OnBootSec=5m
OnUnitActiveSec=5m
Persistent=true

[Install]
WantedBy=timers.target
EOF

systemctl --user daemon-reload
python3 /data/home/shiphelm/scripts/shiphelm/lark-notify.py --dry-run
systemd-run --user --wait --collect --property=EnvironmentFile=%h/.config/shiphelm/lark-notify.env \
  /usr/bin/python3 /data/home/shiphelm/scripts/shiphelm/lark-notify.py --test-message
systemctl --user enable --now shiphelm-lark-notify.timer
systemctl --user list-timers shiphelm-lark-notify.timer --no-pager
```

先预览，再测试机器人，测试消息成功后才启用 timer。Webhook 不可用时事件留在 outbox 重试；重启后 pending 消息继续发送，Lark 已收取但本机未记 sent 时可能重复。

---

## 7. 常见问题 FAQ 与排障手册

### Q1：`worker.js` 的 `fetch` 增加了 `ctx` 参数，代码里其他 `fetch(...)` 需要改吗？不传 `ctx` 会报错吗？
**不需要改，也不会报错。**
- `export default { async fetch(request, env, ctx) }` 是 Cloudflare Workers 运行时约定的 HTTP 入口签名，平台每次请求本来就会自动传入这 3 个参数，原代码只是未用到第 3 个而省写；
- 文件内部发起网络请求写的 `await fetch(url, opts)` 调用的是全局内置 `fetch` API，二者毫不相干；
- 代码里已做了 `if (ctx && typeof ctx.waitUntil === "function")` 防御判断，即便在本地单测手动调 `worker.fetch(req, env)` 不传 `ctx` 也不会报 `TypeError`。

### Q2：GitHub Webhook 配置后返回 `503 Webhook bridge not configured` 怎么排查？
这是 Worker 检测到 `!env.GH_WEBHOOK_SECRET || !env.MULTICA_WEBHOOK_URL` 主动返回的保护错误，按顺序检查 3 点：
1. **核对 Worker 名称与 URL**：确认你添加 Secret 的 Worker 与 GitHub Payload URL 指向的是同一个 Worker（避免配到账号下另一个同名/默认随机名 Worker）；
2. **确认已部署到 Production**：在 **Settings → Variables and Secrets** 核对变量在 Production 下、名称前后无多余空格，并点击 **Deploy**；
3. **避免旧版 Edit code 覆盖**：如果在加完 Secret 后，又在之前打开未刷新的 **Edit code** 标签页点了 Deploy，可能丢掉新绑定——刷新页面后重新确认最新版本再测试。

### Q3：Webhook `ping` 通了，但给 Issue 贴 `task-todo` 没反应？
检查 GitHub Webhook 的 **Events** 是否仍停留在默认的 **`Just the push event`（`events: ["push"]`）**。必须切换为 **Let me select individual events → 仅勾选 `Issues`**。

### Q4：为什么在自己电脑跑 `multica daemon status` 显示 `stopped`？
`multica daemon status` 查询的是**当前执行命令这台机器**的本地 daemon。在个人电脑上跑显示 `stopped` 不代表云端开发机异常；应通过 `multica runtime list`（确认 `Codex (instabox-mydev)` / `Antigravity (instabox-mydev)` 为 `online`）或登录 Instabox 查看 `systemctl --user is-active multica-daemon.service`。

### Q5：MultiCA 只有一个内置 `in_review` 状态（不新增 `ready_for_dev`），如何区分 Verifier 审验中与人类验收？
通过三层信号区分，且**只有 Verifier 输出 `VERIFIER_RESULT: PASS` 后才进入人类 dev 验收阶段**：
1. **GitHub 标签**：Verifier 审验中为 `task-agent-doing`；PASS 后切为 `task-reviewing`；
2. **MultiCA 评论与活跃 Run**：Dispatcher 通过 `multica agent tasks` 查真实活跃 Run，不数静态 `in_review` 数量；
3. **Verifier 阶段 0 幂等短路**：若最新 Worker `HEAD SHA` 已有 `VERIFIER_RESULT: PASS`，再次进入 `in_review` 时首步直接退出，绝不重复审验。

### Q6：`blocked` 为什么不配置自动恢复 handoff？Agent Run 崩溃/超时怎么自动恢复？
- `blocked` 对应缺验收条件、凭据红线、SHA 不一致或超过 3 次打回，必须人工介入决策后手动移回 `in_progress` 或 `in_review`，不能无条件自动重试。
- Agent Run 自身因崩溃、超时（看门狗 `45m/15m/15m`）或 Instabox 休眠/冷却中断，由 **`ShipHelm Dispatcher` / [scripts/shiphelm/dispatch.py](../../scripts/shiphelm/dispatch.py)** 兜底：先查 `multica issue runs --active` 确认无活跃 Run、非 `PASS` 待人工态且**非 5h 额度/429 失败（额度失败严格让权给 `multica-quota-recover.py`）**，再调用 `multica issue rerun-task <run-id>` 最多自动恢复 **1 次**；仍失败则转 `blocked` + GitHub `task-failed`/`task-blocked` 交人工介入。

### Q7：MultiCA 触发成功了，但 Antigravity (`agy`) Worker 报 `authentication failed or timed out`（卡住 60 秒失败）？
- **根因**：在交互式 SSH 终端中，`agy` 检测到 `SSH_CONNECTION` 后会直接读取文件型 OAuth 凭据（`~/.gemini/antigravity-cli/antigravity-oauth-token-unified`）；但在 `systemd` 后台服务（`multica-daemon.service`）中缺少 `SSH_CONNECTION` 且系统没有桌面 `org.freedesktop.secrets` 密钥环，导致 `agy -p` 退回交互式 OAuth 链接等待 60 秒后超时。
- **修复**：在 `~/.config/systemd/user/multica-daemon.service.d/10-dev-env.conf` 中补充：
  ```ini
  Environment="SSH_CONNECTION=127.0.0.1 1 127.0.0.1 22"
  ```
  然后执行 `systemctl --user daemon-reload && systemctl --user restart multica-daemon.service`，再用 `multica issue rerun-task <run-id> --fresh` 重跑即可立即恢复。

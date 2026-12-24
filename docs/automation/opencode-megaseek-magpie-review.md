# OpenCode + Magpie + MegaSeek（纯免费多源）接入 Verifier / Dispatcher 对抗性评审与本机实施方案

> 状态：**评审与实验方案（目标未正式上线）**  
> 硬约束：**零付费 API 预算（不使用 DeepSeek 官方 API 等付费源）**；仅通过 **MegaSeek（2–3 个账号）+ 其他免费异源** 支撑本机 `ShipHelm Verifier` / `ShipHelm Dispatcher` **单任务执行**。  
> 关联文档：[MultiCA 自动化工作流方案](multica-workflow.md) · [Instabox 开发环境搭建手册](../instabox-dev-setup.md) · [仓库级硬不变量](../../AGENTS.md)

---

## 0. 评审总结论（TL;DR）

基于本机 `magpie 0.1.7338` 实测日志、本机内置 `magpie presets` 能力与 ShipHelm 现有自动化脚本（[dispatch.py](../../scripts/shiphelm/dispatch.py)、[multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py)）的交叉验证，在**严格零付费**约束下采用对抗性红队评审后的结论如下：

| 目标角色 | 仅靠「2–3 个 MegaSeek 账号」可行性 | 「MegaSeek + 免费异源分层」可行性 | 推荐结论 |
| --- | --- | --- | --- |
| **Dispatcher（单任务）** | **有条件可行（中等风险）** | **可行（推荐落地）** | 核心逻辑已由 `dispatch.py` 确定性化（仅 3–8 轮、15K–40K 上下文）；先上 `first-token=45s` + 免费异源兜底（如 `nvidia` / `opencode-zen` / `modelscope`）+ 修正 `multica-quota-recover.py` 误冻结 |
| **Verifier（单任务）** | **不推荐直接替代 Codex（高风险）** | **仅在通过「128K 长上下文筛查 + 历史 PR 盲测」后可灰度** | 15–40 轮 × 100K–144K 上下文下，纯 2–3 个 MegaSeek 易同源连环 80s 429 撞超时；免费异源大多卡在 TPM/上下文上限或跨模型 `tool_calls` 400 报错，必须先筛出真正过关的 ≥128K 免费异源并完成 3 PR 盲测 |

**最关键的两句话结论**：
1. 本机实测铁证表明，**「卡满 80 秒才返 429」100% 是 MegaSeek 上游内部队列 80s 硬超时（H1），而非触发单账号 10 RPM / 3 并发上限**。把 MegaSeek 从 2 个加到 3 个**无法打破同源拥堵相关性**，无 `first-token` 截断时反而会把最坏等待线性放大到 `80s × 3 = 240s`。
2. 在零付费前提下，真正有效的架构升级不是盲目增加 MegaSeek 账号数，而是 **「`first-token=45s` 提前截断 + 按上下文规模拆分免费异源」**：把轻量请求（`small_model` / Dispatcher）分流出去，并为长上下文主路由引入**真正支持 ≥128K 上下文与高 TPM 的免费异源**（而非随便塞入低 TPM 免费源制造「假兜底」）。

---

## 1. 本机实测取证（颠覆原分析的 4 个核心事实）

已对本机正在运行的 `magpie 0.1.7338`、`multica 0.17.1`（支持 `antigravity, claude, codex, opencode` 四个 Runtime）及过去 72 小时真实流量做了只读取证（账号名均已脱敏为 `acct_1`、`acct_2`）：

### 1.1 实测核心指标（72h / 156 条记录 / 121 条路由 / 4 个 OpenCode 会话）

| 指标 | 本机实测值 | 工程含义 |
| --- | --- | --- |
| 上游尝试总数 / 429 次数 | 151 次尝试中 **37 次 429（24.5%）**；121 条路由中 **28 条（23.1%）** 撞 429 | 每 4 次请求约有 1 次撞 429，属于常态故障而非偶发抖动 |
| 路由最终失败（透传 429 给 OpenCode） | **6 条路由（5.0%）** 最终以 429 失败，最长 `180.4s` | 在 25–30 轮长任务中，触发至少一次透传 429 的概率极高 |
| 429 单次 try 耗时分布 | **27/37 次精准落在 `80,054–80,225 ms`**（p50=`80.1s`，p90=`180.2s`） | **铁证锁定 H1**：上游服务端存在 **80.0s 固定队列超时**，超时后统一吐 429 |
| 429 错误体与 `fail` 字段 | 100% 为 `Too many requests right now. Please retry in a moment.`；`fail="rate"`、`rejected=false`、`own_ms=28–48ms` | **彻底排除 H5（本地闸 429）**，且响应不带 `Retry-After`，触发 magpie 默认 `60s cooldown` |
| 200 成功耗时与首字延迟 | `duration_ms` p50=**21.0s**、p90=**136.9s**、max=**235.1s**；`ttft_ms` p50=**21.0s** | 真实 OpenCode 代理会话上下文为 **46K–144K（p50=108K）**，正常首字已是 15–30s，远慢于第三方博客小上下文实测的 12s |
| Prompt Cache 命中率 | `cache_read > 0` 仅 **60/114（52.6%）** | 一旦跨账号切号，100K+ 上下文缓存清零，切号后的首字实测飙升至 **57–73s** |
| 当前 magpie 限流配置 | `queue`（不限）、`rpm`（不限）、`at-once`（不限）、`sessions`（不限）、`first-token`（未配） | 当前全部为默认开放状态，请求会死等上游 80s 吐 429 |

### 1.2 四个被实测直接推翻的常见误判

1. **误判 1：「429 是因为 OpenCode 并发打满了 10 RPM / 3 并发」→ 已证伪**  
   本机一段完全独立的单会话窗口（44 分钟、无任何其他会话重叠、严格串行并发=1、平均仅 **~1.1 RPM**、局部 **0.5 RPM**）仍出现 **22% 路由撞 80.1s 429**，并有 3 次连续两次 80.1s 429（`80.1s + 20.0s 等待 + 80.1s = 180.2s`）直接失败透传。**单靠 `rpm 8` + `account-concurrency 2` 无法消除此类 429。**
2. **误判 2：「加到 2–3 个 MegaSeek 账号，一个 429 立刻切另一个就快了」→ 已证伪**  
   双账号路由组（`auto/deepseek-v4.1-flash`）多次出现同路由连环双 80s 429：`acct_1` 挂满 `80.1s` 回 429 → 立即切到此前完全空闲的 `acct_2` → **`acct_2` 同样挂满 `80.1s` 回 429** → 切回冷却刚到期的 `acct_1` 耗时 `72.9s` 出首字 → **单轮 `235.1s`（3 分 55 秒）**。证明 80s 429 具有强**同源相关性**（上游推理池全局拥堵或同出口 IP 联动）。
3. **误判 3：「把 `first-token` 设成 10–15s 就能秒切」→ 极高误杀风险**  
   本机 100K+ 上下文正常 200 请求首字中位数已是 **21.0s**（正常单次常在 15–35s，切号重算缓存时可达 47–73s）。设 ≤30s 会把大量本可成功的请求提前掐断重发，反过来制造重试雪崩。
4. **误判 4：「magpie 透传 429 最多重跑一次」→ 与本机守护脚本冲突**  
   [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 捕获到含 `429`/`rate_limit` 的失败 Run 后，因 MegaSeek 报错不含重置时间戳，会回退到 `DEFAULT_BACKOFF_MINUTES = [30, 60, 60, ...]`——**把 1 分钟瞬时拥堵误当成 5h 额度耗尽，硬生生冻结任务 30–60 分钟！**

---

## 2. 多维度对抗性评审（Red-Team Review）

以下在**零付费 API**约束下，从 7 个维度对「**2–3 个 MegaSeek 账号（必要时加其他免费异源）支撑 Verifier / Dispatcher 单任务**」进行红队压力评审。

### 维度 1：架构与延迟可行性（为什么「3 个 MegaSeek」不如「MegaSeek + 免费异源」？）

- **正方主张**：3 个 MegaSeek 账号配 `first-token` 截断，一个卡了切下一个，不够再补其他免费源。
- **红队攻击**：
  1. **同源相关性无法靠数量稀释**：本机已证实空闲的 `acct_2` 会紧跟 `acct_1` 一起 80.1s 429。拥堵期 3 个同源账号配 `first-token=45s`，最坏仍是 `45s × 3 = 135s` 全灭，而且每次切号清零 100K Prompt Cache，导致下一跳本来 18s 能出的首字涨到 40s+，**反而触发级联 `first-token` 误杀**。
  2. **只有异源才能打破同源拥堵**：当 `acct_1`（或 `acct_1 + acct_2`）在 45s 内无首字时，如果下一跳是**完全独立基础设施的免费异源**（非 `api.megaseek.dev`），故障相关性近似降为 0，单轮最坏耗时才真正被封顶。
- **评审判定**：**2 个 MegaSeek + 1–2 个合格免费异源**，在稳定性和延迟上**严格碾压**纯 3 个 MegaSeek 账号。

### 维度 2：单任务时间账与成功率建模（Dispatcher vs Verifier）

结合本机 MultiCA 现行看门狗（`agent_timeout=45m`、`agent_idle_watchdog=15m`、`agent_tool_watchdog=15m`）：

- **Dispatcher 单任务（3–8 轮，上下文 ~15K–40K）**：
  - 核心调度逻辑已在 [scripts/shiphelm/dispatch.py](../../scripts/shiphelm/dispatch.py) 确定性化。
  - 若仅用 2–3 个 MegaSeek，6 轮仍有约 $1 - (1-0.05)^6 \approx 26\%$ 概率撞透传 429 并被 `multica-quota-recover.py` 冻结 30m；**加入 1 个 40K+ 可用免费异源（如 `nvidia` / `opencode-zen` / `modelscope`）+ `first-token=40s` 后**，单任务耗时可稳压在 **1–4 分钟**，透传 429 接近 0。
- **Verifier 单任务（15–40 轮，上下文 80K–144K）**：
  - 需通读 `AGENTS.md`、模块规则、`gh pr diff`、CI 证据并双边贴决策卡片，上下文迅速进入 **100K+ 高延迟区**。
  - **纯 2–3 个 MegaSeek 算账**：30 轮中平均 ~7 次撞 429，任务级透传 429 概率在独立近似下已高达 $1 - (1-0.05)^{30} \approx \mathbf{78\%}$，极易在 25–40 分钟长尾或 OpenCode 静默重试（#57049）中撞穿 `agent_idle_watchdog=15m` 或 `agent_timeout=45m`。
  - **加免费异源后的关键前提**：仅当免费异源本身扛得住 **128K–150K 单次输入 + 工具调用** 时，Verifier 的时延与成功率才能降到可接受区间（8–15 分钟）。
- **评审判定**：Dispatcher **适合先落地**；Verifier **绝不能裸跑纯 3 个 MegaSeek**，必须先验通 ≥128K 免费异源。

### 维度 3：免费异源的「三大隐形陷阱」（红队专项排查）

不花钱用其他免费源，最容易踩入以下 3 个**把兜底变成炸弹**的坑：

1. **陷阱 A：「低上下文 / 低 TPM 假兜底」**  
   Verifier 单次请求动辄 **100K–144K input tokens**。许多免费源（如 `groq` 免费档、`modelscope` 部分模型、`openrouter` 部分免费端点）存在 **32K–64K 上下文上限** 或 **6K–30K TPM 限流**。MegaSeek 429 后切过去，立刻被返 `413 Payload Too Large` / `400 context_length` / `429 TPM exceeded`，非但兜不住底，还会多浪费一跳甚至触发客户端报错中止。
2. **陷阱 B：「跨模型家族中途切号 400 报错」**  
   OpenCode 在同一个多轮工具调用会话中，如果第 1–10 轮由 DeepSeek（含 `reasoning_content` / 特定 `tool_calls` ID 格式）生成历史，第 11 轮 MegaSeek 429 后中途切到 Gemini 或另一家推理格式不同的免费源，**很容易出现消息 schema 校验 400 错误或工具调用格式畸形**（例如某些后端拒绝带 `reasoning_content` 或严格校验 `tool_call_id` 长度）。  
   → **硬要求**：任何纳入 Verifier 同组兜底的免费源，必须先实测「第 1 轮 MegaSeek 工具调用 → 第 2 轮强制切到该免费源续跑工具调用」不报 400。
3. **陷阱 C：「同出口 IP 免费源二次撞墙 & 每日低 RPD」**  
   Instabox 是固定单出口 IP：部分免费源（如 `opencode-zen` 免费模型，magpie #3491）按出口 IP 限频；`openrouter` 未充值账号免费档 RPD 极低（通常仅 ~50 req/天，跑 2 次 Verifier 就耗尽）；部分免费源还会把请求内容用于模型训练（需确认开源仓库边界内无未脱敏敏感内容）。

#### 本机 `magpie presets` 原生支持的免费异源红队筛选表

| 免费源（`magpie` preset） | 上下文 / TPM 实测门槛 | 跨模型中途切换兼容性 | 主要短板（红队风险） | 推荐分工定位 |
| --- | --- | --- | --- | --- |
| **`nvidia`（NVIDIA NIM 免费 Key）** | 多款 DeepSeek / Qwen / GLM 模型支持 **128K+**，无极低 TPM 硬死穴 | **高**（可选同系 DeepSeek / Qwen 模型，工具调用风格最接近） | 高峰期延迟有波动；需实测所选模型在 OpenCode 下的 `tool_calls` 稳定性 | **主推：Verifier + Dispatcher 一级免费异源兜底** |
| **`google`（Google AI Studio / Gemini 免费档）** | **1M 上下文**，完全碾压 144K 输入，代码审验能力强 | **中-低**（跨家族切号需实测历史 `tool_calls`/思考字段兼容，且清零缓存） | 免费档 RPM/RPD 较紧；免费层数据隐私条款宽松（仅限公开开源内容） | **候选：Verifier 长上下文兜底（须先测中途切号不 400）** |
| **`opencode-zen`（免 Key 原生预设）** | 随官方免费池轮换，部分模型支持大上下文 | **极高**（OpenCode 官方直接适配） | 按出口 IP 限频（#3491）；高峰期同样易 429；免费池模型会动态下线 | **推荐：`small_model` + Dispatcher 兜底 / Verifier 二级兜底** |
| **`modelscope`（魔搭免费推理 API）** | 每日免费额度较宽裕（通常 ~2000 req/天），但部分模型上下文仅 32K–64K | **中-高**（同系 Qwen / DeepSeek 模型） | 需逐个核实目标模型上下文是否 ≥128K；高峰期偶发限速 | **推荐：Dispatcher 兜底 / `small_model`（核实 ≥128K 后才可入 Verifier）** |
| **`openrouter`（`:free` 模型）** | 部分模型 128K+ | **中**（取决于具体免费模型） | 未充值账号每日仅 ~50 次免费请求（不够 Verifier 重度使用），高峰期 429 严重 | **仅作补充兜底，不作主力** |
| **`groq`** | 首字极快，但免费档 **TPM 极低**（常 6K–12K TPM） | 中 | **100K 上下文单次请求即撞 TPM 拒掉** | **严禁放进 Verifier 路由组！仅可用于 `small_model`（标题/短摘要）** |

### 维度 4：MultiCA 自动化闭环与看门狗冲突

1. **`multica-quota-recover.py` 误冻结 30–60 分钟（已代码实锤）**：[scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 对无重置时间的 429 统一执行 `30m → 60m` 退避，接入 OpenCode 免费池前必须按 Runtime/Provider 区分短退避（如 `2m → 5m`），否则偶发透传 429 就会卡死半小时。
2. **`agent_idle_watchdog=15m` 误杀**：OpenCode 透传 429 静默 sleep（#57049）超 15 分钟会被强杀并消耗 `dispatch.py` 唯一的 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`。
3. **#6318 流式畸形响应**：所有候选均无时间 429 时，部分路径可能向流式客户端返 `200 + api_error/server_error`，导致任务直接失败。
4. **单机 8 小时窗口损耗**：Verifier 若因连环 429 拖到 30 分钟/次，会快速耗尽 Instabox Free 的 8h 运行额度并触发递增冷却惩罚。

### 维度 5：模型质量与「异构审验」安全边界

- ShipHelm 要求 Verifier 承担 `main` 合入前最后一道自动安全门禁（公开卫生红线、6 类凭据隔离、跨端锁点、禁止前端新增 JSDOM 渲染单测、规范输出人类决策卡片）。
- `deepseek-v4.1-flash`（叠加第三方免费中转潜在量化/降级风险）在 100K+ 上下文下的长规则遵循能力弱于 Codex。
- **对抗原则**：Dispatcher 有 `dispatch.py` 确定性 Fail-Closed 兜底，可先上线；**Verifier 必须拿 3 个历史真实 PR 做盲测对照（与 Codex Verifier 逐项比对）**，0 漏检高危红线才允许替换或灰度。

### 维度 6：合规、同 IP 封号与运维隐性成本账

- **MegaSeek 条款红线**：明文「One account per person」，且隐私政策记录注册 IP + 每 Key 每日请求 IP。在 Instabox 单固定出口 IP 上放 3 个 MegaSeek 账号，**存在随时一锅端封禁的风险**。
- **纯免费方案的真实代价是「工程复杂度换 0 元账单」**：省下 API 费用后，代价转移到了 ① 免费源变动/下线维护、② 跨源切号兼容性测试、③ 同 IP 限频隔离。因此免费源池**宁缺毋滥（控制在 2–3 个已验证源）**，绝不要堆砌 5–6 个未经验证的弱免费源，否则排障成本会高于收益。

### 维度 7：原排查文档的技术漏洞清单（一并修正）

1. **方案 C 漏配 `account-concurrency`**：不设并发上限，`queue refuse` 对并发闸不生效。
2. **`rpm` + `queue refuse` 交互盲区**：`MaxRPM` 等待上限为 `min(2m, QueueWait)`，必须显式设短 `QueueWait`（如 `queue 1 3`）或实测验证 `NoQueue` 对 RPM 生效，避免本地默等 2 分钟。
3. **漏检 H6（`stays: strict` 亲和锁死与慢首字叠加）**：实施前先导出完整 provider/group 配置快照。
4. **issue 版本依赖**：#2410 原为嵌套组不读内层 Patience 的 bug；#2939/#6318 行为须以本机 `magpie 0.1.7338` 实测为准。
5. **Step 2 脚本缺陷**：`max_tokens: 1` 太快无法构成真实并发，且组间未间隔 >65s 会混入 10 RPM 干扰。

---

## 3. 本机开发环境实施方案（纯免费双阶段路径）

采用 **「先用免费异源分层落地（方案 A，推荐），同时保留 2–3 个 MegaSeek 账号的针对 H1 调优基线（方案 B）」**，不引入任何付费 API。

### 3.1 推荐架构：按上下文分层的纯免费多源拓扑

```text
OpenCode
 ├── small_model（标题/摘要，<8K 上下文）
 │    └── 轻量快速免费组：opencode-zen / groq / modelscope（彻底移出 MegaSeek）
 │
 ├── Dispatcher 专用组（15K–40K 上下文，routing=order, stays=auto, patience=10s）
 │    ├── 1. MegaSeek（1–2 号，first-token=40s, rest-cap=2m）
 │    ├── 2. nvidia（DeepSeek/Qwen 模型，异源兜底）
 │    └── 3. opencode-zen 或 modelscope（二级免费兜底）
 │
 └── Verifier 专用组（80K–144K 长上下文，routing=order, stays=auto, patience=10s）
      ├── 1. MegaSeek（1–2 号，first-token=45s, rest-cap=2m）
      ├── 2. nvidia（已实测 >=128K + tool_calls 兼容模型，一级异源兜底）
      └── 3. google Gemini 免费档 或 opencode-zen >=128K 模型（二级兜底，须先过中途切号测试）
```

> **为什么推荐「1–2 个 MegaSeek + 1–2 个异源免费」而不是「纯 3 个 MegaSeek」？**  
> ① 少开 1 个 MegaSeek 账号可降低同 IP 批量注册风控暴露面；② 任何 MegaSeek 上游拥堵（80s 队列超时）在 45s 处立刻切到完全独立基础设施的免费异源，彻底斩断 `80s × 3` 连环卡顿。

---

### 3.2 方案 A 实操命令（推荐：MegaSeek + 免费异源分层）

> 所有 `<placeholder>` 替换为本机实际 provider/group ID；所有免费源 Key 仅通过 `-` 从终端交互输入，严禁写入脚本或提交仓库。

#### Step 1：接入免费异源（按需选 2 个，利用本机 `magpie 0.1.7338` 原生 preset）
```bash
# 1. 免 Key 原生免费源（适合 small_model + Dispatcher/二级兜底）
magpie provider add opencode-zen

# 2. NVIDIA NIM 免费 Key（主推：大上下文 + 同系 DeepSeek/Qwen 模型）
magpie provider add nvidia -

# 3. 可选补充：Google AI Studio 免费 Key（1M 上下文，适合 Verifier 二级兜底）
# magpie provider add google -

# 4. 可选补充：ModelScope 免费 Key（适合 Dispatcher / small_model）
# magpie provider add modelscope -

# 查看已加载的可用模型清单
magpie providers
```

#### Step 2：对 MegaSeek 账号打上「针对 H1（80s 队列超时）」的正确参数
```bash
for p in <megaseek-acct-1> <megaseek-acct-2>; do
  # 第一杠杆：在 80s 队列硬超时前截断切源（兼顾 100K 上下文正常 15-35s 首字）
  magpie provider first-token "$p" 45

  # 防护性护栏（避免并发打穿 3 槽，且显式设短等待避免 rpmWait 默等 2m）
  magpie provider rpm "$p" 8
  magpie provider queue "$p" 1 3
  magpie provider sessions "$p" 1

  # 限制最长冷却，防止短暂 429 指数退避到 30 分钟
  magpie provider rest-cap "$p" 2m
done

# 对每个账号/Key 补齐并发上限 2（留 1 槽防断连竞态）
magpie provider account-concurrency <megaseek-acct-1> <key-id-1> 2
magpie provider account-concurrency <megaseek-acct-2> <key-id-2> 2
```
> 若确定改回严格单 MegaSeek 账号合规模式，仅保留 `<megaseek-acct-1>` 并将 `queue` 改为 `refuse`（前提是组内已验证有可用免费异源且实测超 8 RPM 不会触发本地 2m 等待）。

#### Step 3：配置路由组策略（保住缓存 + 压低全灭空转）
- **Dispatcher 路由组**：
  - 顺序：`MegaSeek` → `nvidia`（或 `modelscope`）→ `opencode-zen`；
  - `routing = order`（日常优先保缓存，避免纯 `rotate` 把 100K 缓存全打碎）；
  - `stays = auto`（429/超时立即切下一个成员，不锁死）；
  - `patience = 10s`（有异源兜底，不在 MegaSeek 上长等）。
- **Verifier 路由组**：
  - 顺序：`MegaSeek` → `nvidia`（仅选已实测 ≥128K 模型）→ `google` / `opencode-zen`（仅选已过中途切号测试的模型）；
  - `routing = order`，`stays = auto`，`patience = 10s`。
- **OpenCode `small_model` 拆分**：
  - 在 OpenCode 配置中把 `small_model` 单独指向 `opencode-zen`（或 `groq` / `modelscope`），彻底不再消耗 MegaSeek 的 10 RPM 与 3 并发。

---

### 3.3 方案 B 实操基线（若先用纯 2–3 个 MegaSeek 账号压测验证）

如果希望先不动外部免费源、直接测「3 个 MegaSeek 账号到底能不能扛住单任务」，请按以下**针对 H1 修正后的基线**配置，**不要**沿用原文档中无效的「只压 RPM」做法：

1. 对 `<megaseek-acct-1>` / `<megaseek-acct-2>` / `<megaseek-acct-3>` 全部执行 Step 2 的 `first-token 45`、`rpm 8`、`queue 1 3`、`sessions 1`、`rest-cap 2m`、`account-concurrency 2`。
2. 路由组设为 `routing = fast`（或 `order`）+ `stays = auto` + `patience = 15s`（**不要设为 `off`**，无异源兜底时 `off` 会把 429 直接抛给 OpenCode 触发 #57049 长 sleep；也**不要设为默认 60s/240s**，避免全灭空转）。
3. **严格单任务隔离**：测试期间绝不并发启动两个 OpenCode 任务，也不在交互会话中共用这 3 个账号。
4. 一旦触发第 4.3 节任一条止损红线（特别是同路由连环 2+ 账号 45s 超时率 >10%），立刻按 3.2 节接入 `nvidia` / `opencode-zen` / `google` 切入方案 A。

---

### 3.4 接入 MultiCA 前必做的 2 项兼容性改造

1. **改造 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 退避区分**：
   - 现状：任何含 `429`/`rate_limit` 且无重置时间的失败 Run 都会被冻结 `30m → 60m`。
   - 建议：为 `opencode` Runtime（或免费中转短暂 429）配置独立短退避（如 `2m → 5m → 10m`），与 Codex / Antigravity 的 5h 额度退避（`30m → 60m`）解耦。
2. **先做「中途切源冒烟测试」再接 Verifier**：
   - 手动跑一个带多轮工具调用的 OpenCode 会话（上下文推到 >80K），中途人为模拟 MegaSeek 不可用（或临时调整组顺序强制切到 `nvidia` / `google` / `opencode-zen`），确认续跑工具调用 **0 次 400 schema 报错**，才允许该免费源进入 Verifier 路由组。

---

## 4. 验证方案、盲测对照与止损退出门禁（Go / No-Go）

### 4.1 观测与验收命令
```bash
# 1. 导出改动前后统计（对比 429 率、透传失败率、p50/p90 耗时、ttft、实际命中的 provider 分布）
magpie usage --last 24h --csv

# 2. 抽检慢请求或触发切源的路由，确认：
#    - 无 80s 单 try（应在 ~45s 被 first-token 截断切走）
#    - 无 180s+ 空转
#    - 切到免费异源后首跳即 200 成功
magpie route <route_id> --json

# 3. 确认本机并发队列无积压
curl -s http://127.0.0.1:3425/v1/magpie/concurrency
```

### 4.2 分角色准入门禁（全部达标才可进入日常自动化）

| 检查项 | Dispatcher 准入门禁 | Verifier 准入门禁 |
| --- | --- | --- |
| 样本量 | 连续 10 次单任务（含正常派单 + 积压/阻断分支） | 连续 5 次真实 PR 审验 + **3 个历史 PR 盲测对照** |
| 成功率与透传 429 | 成功率 ≥ 95%，透传 429 致失败 = **0** | 成功率 = **100%**，透传 429 致失败 = **0** |
| 跨源切换兼容性 | 切免费异源工具调用 400 报错 = **0** | 100K+ 上下文中途切免费异源 400/413 报错 = **0** |
| 单任务总耗时 | ≤ 3 分钟 | ≤ 15 分钟（远低于 `agent_timeout=45m`） |
| 单轮延迟控制 | 无 80s 单 try，无 `agent_idle_watchdog=15m` 触发 | 无 80s 单 try，无 `agent_idle_watchdog=15m` 触发 |
| 质量与安全红线 | 0 次违背 Fail-Closed / 重复建单 / 误改标签 | **与 Codex Verifier 盲测对比：0 漏检高危红线**（凭据/越界/缺真实浏览器证据），决策卡片契约 100% 合规 |

### 4.3 止损红线（触发即切换/回退）

1. **纯 3 账号止损 → 切方案 A（加免费异源）**：配置 `first-token=45s` 后，同路由内连续 2 个 MegaSeek 账号超时/429 的比例 > **10%**，或任一账号出现风控/封禁提示；
2. **免费异源剔除条件**：某免费异源在 100K+ 上下文下出现任意 1 次 `413/400` 协议/长度报错或日额度不足支撑 3 次单任务，立刻移出 Verifier 路由组（仅降级给 `small_model` 或 Dispatcher）；
3. **Verifier 质量止损 → 回退 Codex**：历史 PR 盲测中出现**任意 1 次**漏审模块 `AGENTS.md` 硬不变量或误放行 `VERIFIER_RESULT: PASS`，保持 Verifier 留在 Codex Runtime，仅将 Dispatcher 迁至 OpenCode 免费多源方案。

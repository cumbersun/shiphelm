# OpenCode + Magpie + MegaSeek 接入 Verifier / Dispatcher 对抗性评审与本机实施方案

> 状态：**评审与实验方案（目标未正式上线）**  
> 关联文档：[MultiCA 自动化工作流方案](multica-workflow.md) · [Instabox 开发环境搭建手册](../instabox-dev-setup.md) · [仓库级硬不变量](../../AGENTS.md)  
> 评审目标：评估在本机 Instabox 开发环境中，使用 **2–3 个 MegaSeek 账号（经 magpie 聚合给 OpenCode）** 支撑 `ShipHelm Verifier` / `ShipHelm Dispatcher` **单任务执行**的可行性、合理性与落地配置。

---

## 0. 评审总结论（TL;DR）

基于本机 `magpie 0.1.7338` 实测日志与 ShipHelm 现有自动化脚本（[dispatch.py](../../scripts/shiphelm/dispatch.py)、[multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py)）的交叉验证，采用**对抗性红队评审**后的最终结论如下：

| 目标角色 | 仅靠「2–3 个 MegaSeek 账号」可行性 | 核心风险 | 推荐结论 |
| --- | --- | --- | --- |
| **Dispatcher（单任务）** | **有条件可行（中等风险）** | 核心调度已由 `dispatch.py` 确定性实现，仅需 3–8 轮对话；但仍面临 24.5% 上游 80s 429、透传后被 `multica-quota-recover.py` 误冻结 30m、以及同 IP 多账号封禁风险 | **可先小范围试点**；建议配 `first-token` 截断 + 异源兜底，而非纯靠多账号硬扛 |
| **Verifier（单任务）** | **不推荐直接替代 Codex（高风险）** | 15–40 轮 × 100K+ 上下文下，单任务撞透传 429 概率高、耗时易逼近 `agent_timeout=45m`；且 `deepseek-v4.1-flash` 存在长上下文漏审安全红线风险 | **禁止未经盲测直接替换**；必须先走「单 MegaSeek + 官方 API 异源兜底」并通过与 Codex 的历史 PR 盲测对照 |

**最关键的一句话结论**：  
本机实测铁证表明，**「卡满 80 秒才返 429」100% 是 MegaSeek 上游内部队列 80s 硬超时（H1），而非触发单账号 10 RPM / 3 并发上限**。在无 `first-token` 截断和异源兜底的情况下，把 MegaSeek 账号从 2 个加到 3 个**无法根治 3–4 分钟长尾**，反而可能在同源拥堵时把最坏等待线性放大到 `80s × 3 = 240s`，同时引入「一人多号 + 单固定出口 IP」的账号团灭风险。

---

## 1. 本机实测取证（颠覆原分析的 4 个核心事实）

在制定任何改动前，已对本机正在运行的 `magpie 0.1.7338`、`multica 0.17.1`（已识别 `antigravity, claude, codex, opencode` 四个 Runtime）及过去 72 小时真实流量做了只读取证（以下账号名均已脱敏为 `acct_1`、`acct_2`）：

### 1.1 实测核心指标（72h / 156 条记录 / 121 条路由 / 4 个 OpenCode 会话）

| 指标 | 本机实测值 | 工程含义 |
| --- | --- | --- |
| 上游尝试总数 / 429 次数 | 151 次尝试中 **37 次 429（24.5%）**；121 条路由中 **28 条（23.1%）** 撞 429 | 每 4 次请求就有约 1 次撞 429，属于常态故障而非偶发抖动 |
| 路由最终失败（透传 429 给 OpenCode） | **6 条路由（5.0%）** 最终以 429 失败，最长 `180.4s` | 在 25–30 轮长任务中，触发至少一次透传 429 的概率极高 |
| 429 单次 try 耗时分布 | **27/37 次精准落在 `80,054–80,225 ms`**（p50=`80.1s`，p90=`180.2s`） | **铁证锁定 H1**：上游服务端存在 **80.0s 固定队列超时**，超时后统一吐 429 |
| 429 错误体与 `fail` 字段 | 100% 为 `Too many requests right now. Please retry in a moment.`；`fail="rate"`、`rejected=false`、`own_ms=28–48ms` | **彻底排除 H5（本地闸 429）**，且响应不带 `Retry-After`，触发 magpie 默认 `60s cooldown` |
| 200 成功耗时与首字延迟 | `duration_ms` p50=**21.0s**、p90=**136.9s**、max=**235.1s**；`ttft_ms` p50=**21.0s** | 真实 OpenCode 代理会话上下文为 **46K–144K（p50=108K）**，正常首字已是 15–30s，远慢于第三方博客小上下文实测的 12s |
| Prompt Cache 命中率 | `cache_read > 0` 仅 **60/114（52.6%）** | 一旦跨账号切号，100K+ 上下文缓存清零，切号后的首字实测飙升至 **57–73s** |
| 当前 magpie 限流配置 | `queue`（不限）、`rpm`（不限）、`at-once`（不限）、`sessions`（不限）、`first-token`（未配） | 当前全部为默认开放状态，请求会死等上游 80s 吐 429 |

### 1.2 四个被实测直接推翻的常见误判

1. **误判 1：「429 是因为 OpenCode 并发打满了 10 RPM / 3 并发」→ 已证伪**  
   在本机一段完全独立的单会话窗口（持续 44 分钟、无任何其他会话重叠、严格串行并发=1、平均速率仅 **~1.1 RPM**，部分区间仅 **0.5 RPM**）中，仍然出现 **22% 路由撞 80.1s 429**，并有 3 次连续两次 80.1s 429（`80.1s + 20.0s 等待 + 80.1s = 180.2s`）直接失败透传。**因此仅靠 `rpm 8` + `account-concurrency 2` 无法消除此类 429。**
2. **误判 2：「多配 2–3 个 MegaSeek 账号，一个 429 立刻切另一个就快了」→ 已证伪**  
   实测双账号路由组（`auto/deepseek-v4.1-flash`）多次出现同路由连环双 80s 429：  
   - `acct_1` 挂满 `80.1s` 回 429（进入 60s cooldown）→ 立即切到此前完全空闲的 `acct_2` → **`acct_2` 同样挂满 `80.1s` 回 429** → 此时 `acct_1` 的 60s 冷却刚好结束，再切回 `acct_1` 耗时 `72.9s` 返回首字 → **单轮总耗时 `235.1s`（3 分 55 秒）**。  
   这证明 80s 429 具有显著的**同源相关性**（上游推理池全局拥堵或同出口 IP 联动），不是相互独立的故障事件。
3. **误判 3：「把 `first-token` 设为 10–15s 就能秒切」→ 极高误杀风险**  
   本机 100K+ 上下文正常 200 请求的首字中位数就已经是 **21.0s**（正常单次常在 15–35s 区间，切号重算缓存时甚至达 47–73s）。若 `first-token` 设得过短（如 15–20s），会把超过一半本来能成功的请求提前掐断重发，反过来放大重试风暴。
4. **误判 4：「magpie 偶尔透传 429 给 OpenCode 没关系，重跑就行」→ 与本机守护脚本冲突**  
   检查 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 可知：该脚本捕获到含 `429` 或 `rate_limit` 的失败 Run 后，因 MegaSeek 报错文案无重置时间戳，会直接回退到 `DEFAULT_BACKOFF_MINUTES = [30, 60, 60, ...]`——**把本只需 1 分钟恢复的短暂 429 误当成 5h 额度耗尽，硬生生冻结任务 30–60 分钟！**

---

## 2. 多维度对抗性评审（Red-Team Review）

以下从 7 个维度对「**用 2–3 个 MegaSeek 账号支撑 Verifier / Dispatcher 单任务执行**」进行压力攻击与拆解。

### 维度 1：架构与延迟可行性（2–3 个同源账号能否消除 3–4 分钟卡顿？）

- **正方主张**：加到 2–3 个账号，配合 magpie 自动路由和 `first-token` 截断，一个账号卡住就换下一个，单任务应该能跑通。
- **红队攻击**：
  1. **同源相关性破坏容错假设**：容错冗余依赖「故障独立」。本机已观测到空闲的第 2 个账号紧跟着第 1 个账号同样卡满 80.1s 返 429。如果上游推理池整体过载或按 Instabox 出口 IP 限频，3 个同源账号在拥堵窗口内会**一起排队超时**。
  2. **无截断时延迟线性恶化**：设账号数为 $k$，若不配 `first-token`，最坏等待 = $80k$ 秒（2 账号 160s，3 账号 240s）+ 成功首字 20–73s = **3–5 分钟/轮**。
  3. **加 `first-token` 后的两难**：设 `40–45s` 虽能把单次失败从 80s 砍半，但 3 个账号轮一遍仍是 `45s × 3 = 135s`（2 分 15 秒），且每次切号清零 100K Prompt Cache，导致下一跳本来 18s 能出的首字涨到 40s+，**反而触发新一轮 `first-token` 误杀（级联雪崩）**。
- **评审判定**：**仅靠同源 2–3 账号无法稳定消除长尾延迟**。真正能打断 80s 死循环的杠杆是 **「`first-token` 合理截断 + 异源兜底（非 MegaSeek）」**，而不是堆叠更多同源账号。

### 维度 2：单任务时间账与成功率建模（Dispatcher vs Verifier）

结合本机 MultiCA 现行配置（`agent_timeout=45m`、`agent_idle_watchdog=15m`、`agent_tool_watchdog=15m`）：

- **Dispatcher 单任务模型（3–8 轮，上下文 ~15K–40K）**：
  - 核心逻辑已在 [scripts/shiphelm/dispatch.py](../../scripts/shiphelm/dispatch.py) 确定性化，Agent 主要执行脚本、读取 JSON 规划、执行 3 步建单/改标签。
  - 即使按 23% 路由撞 429 估算，6 轮中约 1–2 轮撞 429，叠加 `first-token=40s` 截断后总耗时约 **2–5 分钟**，触发 45m 超时概率很低。
  - **红队质疑**：6 轮中仍有约 $1 - (1 - 0.05)^6 \approx 26\%$ 概率撞上一次透传 429；一旦透传导致 Run 失败，就会被 `multica-quota-recover.py` 冻结 30 分钟，拖慢整条自动化流水线响应。
- **Verifier 单任务模型（15–40 轮，上下文 80K–144K）**：
  - 需读取 `AGENTS.md` + 多份模块规则 + `gh pr view/diff/checks` + 复核 Worker 本地证据 + 双边发表结构化人类验收决策卡片，上下文迅速进入本机实测的 **100K+ 高延迟区**。
  - 按本机实测参数（30 轮、23% 撞 429、5% 路由透传失败、正常 p50=21s）估算：
    - 正常耗时：30 × 21s ≈ 10.5 分钟；
    - 429 浪费（未截断）：~7 × 80–160s ≈ 10–18 分钟；总耗时 **20–30+ 分钟**，偶发连续拥堵即逼近 `agent_timeout=45m`；
    - **任务级透传 429 概率**：按近似独立算 $1 - (1 - 0.05)^{30} \approx \mathbf{78\%}$（实测拥堵期具相关性，风险只会更高）。即使 OpenCode 内部重试扛过去，也可能在 #57049 静默 sleep 中撞上 `agent_idle_watchdog=15m` 被强杀。
- **评审判定**：Dispatcher 在加防误冻结护栏后**勉强可跑**；Verifier 在纯 MegaSeek 方案下**完成率与时延均不可接受**。

### 维度 3：MultiCA 自动化闭环与看门狗耦合风险

- **红队攻击点**：
  1. **`multica-quota-recover.py` 误判冻结（已代码核实）**：MegaSeek 429 报错不含重置时间，会命中 30m→60m 阶梯退避；且该脚本按 provider 金丝雀限流（每 tick 仅恢复 1 条），会把短暂拥堵放大成半小时级卡单。
  2. **`agent_idle_watchdog=15m` 误杀**：OpenCode 收到透传 429 时若带大 `Retry-After`（opencode #57049）或在 `--format json` 无 stdout 静默等待，15 分钟无输出即被 daemon 判定死锁强杀，进而消耗 `dispatch.py` 唯一的 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`。
  3. **magpie #6318 流式畸形响应风险**：当所有候选账号均返回无时间 429 时，部分版本/路径下流式响应可能以 `HTTP 200 + api_error/server_error` 结束，客户端不识别为可重试 429 而直接中止任务。
  4. **状态机并发挤压**：虽然目标是「单任务执行」，但 Verifier 若一次跑 25–35 分钟，会长期占住 `Verifier ≤ 1` 槽位，且占用 Instabox Free 宝贵的 8 小时连续运行预算（见 [Instabox 开发环境搭建手册](../instabox-dev-setup.md)）。
- **评审判定**：接入 MultiCA 前**必须改造或明确区分 OpenCode/MegaSeek 的 429 恢复策略**，不能直接复用 Codex 5h 额度守护逻辑。

### 维度 4：模型质量与「异构审验」安全边界（最容易被忽视的硬伤）

- **正方主张**：`deepseek-v4.1-flash` 跑工具调用看起来能用，省下 Codex 5h 额度给更重要的任务。
- **红队攻击**：
  1. **Verifier 是合入 `main` 前的最后一道自动安全门禁**（见 [MultiCA 自动化工作流方案](multica-workflow.md)）：需精准捕获公开卫生红线（真实密钥/内部域名）、6 类凭据隔离、跨泳道/共享包越界、`apps/frontend` 禁止新增 JSDOM/源码断言单测、以及严格按契约输出人类决策卡片。
  2. **模型定位与中转黑盒风险**：`deepseek-v4.1-flash` 偏快/轻量档，且 MegaSeek 为运营主体不明的第三方免费中转，存在不可观测的量化、上下文截断或静默降级风险；在 100K+ 长上下文下，规则遵循与细粒度 diff 审验能力显著弱于 Codex。
  3. **不对称代价**：Dispatcher 失败最多是不派单（`dispatch.py` 已做 Fail-Closed 与三步原子幂等兜底）；Verifier 漏审则会放行缺陷/凭据红线进入 PR 绿色推荐卡片，破坏人工信任与「异构互审」的初衷。
- **评审判定**：**Dispatcher 可降级试用，Verifier 必须经盲测验证（对比 Codex 漏检率 = 0）后才可考虑**。

### 维度 5：合规、账号封禁与数据隐私风险

- **红队攻击**：
  1. **明文违约 + 单点团灭**：MegaSeek 条款明文规定「One account per person」，隐私政策明确记录 `IP address per key per UTC day` 与注册 IP。Instabox 为**单一固定出口 IP**，在此环境下轮换 2–3 个 MegaSeek 账号，触发风控时不是封 1 个，而是**全部账号同时封禁**，导致依赖它的自动化角色瞬间停摆。
  2. **第三方不明中转隐私边界**：Verifier 会把完整 PR diff、架构规则与工作流上下文发送至 `api.megaseek.dev`。虽为开源仓库，但本地未脱敏草稿或临时日志一旦混入上下文将直接外发给主体不明的第三方服务。
- **评审判定**：**多账号轮换不可作为长期基础设施依赖**；若要长期稳定运行，必须回到「单账号合规 + 正规 API 兜底」。

### 维度 6：经济学与工程 ROI 对抗

- **算一笔硬账（来自本机 `magpie usage` 日志）**：
  - 本机实测 100K input tokens 单次调用参考成本约 **$0.008–$0.015**；
  - 走 **DeepSeek 官方 API**（原生高命中 Prefix Cache，无 80s 队列超时、无 10 RPM 瓶颈）：
    - 1 次完整的 **Dispatcher** 单任务（~5 轮）成本 **< ¥0.10**；
    - 1 次完整的 **Verifier** 单任务（~25 轮）成本约 **¥0.30–¥1.50**。
  - 若采用 **「单 MegaSeek 账号主用 + DeepSeek 官方 API 兜底」**：约 75%–80% 正常流量仍免费走 MegaSeek，仅 20%–25% 的 429/超时溢出切官方 API，单次 Verifier 实付成本降至 **¥0.10–¥0.40**，而稳定性从「经常卡 3–4 分钟/高概率超时」跃升至 **99%+ 稳定**。
- **红队反问**：为了省每任务几毛钱，付出 ① 封号团灭风险、② 任务超时返工、③ 调参维护成本、④ 漏审安全风险，**在工程 ROI 上是不划算的**。

### 维度 7：原排查文档的技术漏洞汇总（实施前需一并修正）

1. **方案 C 命令漏配 `account-concurrency`**：仅配 `queue refuse` + `rpm 8` 但不设并发上限，`queue refuse` 对并发闸不生效。
2. **`rpm` + `queue refuse` 交互盲区**：`MaxRPM` 等待上限为 `min(2m, QueueWait)`，需实测确认 `NoQueue` 是否同时跳过 RPM 本地等待，否则超限仍会本地干等最多 2 分钟。
3. **假设表遗漏 H6（`stays: strict` 亲和锁死与慢首字叠加）**：实施前必须导出 provider/group 完整配置快照。
4. **issue 行为与版本绑定**：#2410 原为嵌套组不读内层 Patience 的 bug；#2939（`fail: "local"`）与 #6318 修复状态均须以本机 `magpie 0.1.7338` 实测为准。
5. **Step 2 并发口径脚本缺陷**：`max_tokens: 1` 请求结束过快无法形成真实并发，且 A/B/C 三组之间必须间隔 >65s 否则混入 10 RPM 干扰（在单账号合规前提下无需测试多账号/换 IP）。

---

## 3. 本机开发环境实施方案（两条路径对照）

### 3.1 路径对比决策表

| 维度 | 路径 A（强烈推荐）：单 MegaSeek + 异源官方兜底 | 路径 B（极限实验）：纯 2–3 个 MegaSeek 账号 |
| --- | --- | --- |
| 账号合规性 | 合规（单账号），无团灭封号风险 | 违反「一人一账号」，同 IP 存在全封风险 |
| 抗 80s 同源拥堵能力 | **高**：45s 首字超时即切异源，立刻成功 | **低**：同源拥堵时 2–3 个账号可能连续 45s 超时 |
| 单任务耗时（Verifier） | 可控（约 6–12 分钟） | 波动大（12–30+ 分钟，拥堵期易失败） |
| 适用角色 | Dispatcher（推荐）+ Verifier（盲测通过后） | 仅建议 Dispatcher 开发期实验，不建议正式 Verifier |
| 实付 API 成本 | 极低（仅 20% 溢出流量付费，约 ¥0.1–0.4/次） | ¥0（但隐性时间与故障成本高） |

---

### 3.2 路径 A 落地步骤（推荐：单 MegaSeek 主用 + DeepSeek 官方 API 兜底）

> 所有 `<placeholder>` 替换为本机实际 provider/group ID；密钥仅在终端交互输入（`magpie provider add deepseek -`），严禁写入脚本或提交仓库。

#### Step 1：配置异源兜底供应商（DeepSeek 官方 API）
```bash
# 交互式从 stdin 读入 Key，避免进入 shell 历史
magpie provider add deepseek -
```

#### Step 2：为 MegaSeek 单账号配置「针对 H1（80s 超时）」的截断参数
```bash
# 1. 第一杠杆：首字超时截断（避开上游 80s 死等，同时容忍 100K 上下文正常 15-35s 首字）
magpie provider first-token <megaseek-acct-1> 45

# 2. 防护性并发与 RPM 护栏（有异源兜底时，满载即让位不本地干等）
magpie provider account-concurrency <megaseek-acct-1> <key-id> 2
magpie provider rpm <megaseek-acct-1> 8
magpie provider queue <megaseek-acct-1> refuse

# 3. 限制最长冷却，避免短暂 429 指数退避到 30 分钟
magpie provider rest-cap <megaseek-acct-1> 2m
```

#### Step 3：配置固定优先级路由组（先白嫖 MegaSeek，超时/429 毫秒级切官方）
- 在 magpie 中将组（或新建专用组）配置为：
  - 成员顺序：`1. <megaseek-acct-1>/deepseek-v4.1-flash` → `2. deepseek/<官方对应模型>`
  - `routing = order`（日常优先吃免费额度，异常立刻切兜底）
  - `stays = auto`（429 不锁死账号）
  - `patience = 5s` 或 `off`（有异源兜底，无需在 MegaSeek 上反复 replan 空转；注意验证顶层组生效，规避嵌套组 #2410）

#### Step 4：OpenCode 侧拆分 `small_model`（立减隐形请求消耗）
- 将 OpenCode 配置中的 `small_model`（标题生成、摘要、轻量辅助任务）单独指向 **DeepSeek 官方 API**（或非 MegaSeek 模型），避免辅助请求与主对话争抢 10 RPM / 3 并发和触发 80s 队列超时。

---

### 3.3 路径 B 落地步骤（若仍坚持用 2–3 个 MegaSeek 账号做本机单任务实验）

> [!WARNING]
> 本路径**仅作为本机开发环境的极限验证方案**，明确伴随以下已确认风险：① 违反 MegaSeek 单账号条款的团灭封号风险；② 同源 80s 拥堵时仍可能全灭；③ 未经盲测前不得替代 Codex 承担 Verifier 正式防线。

#### Step 1：把核心杠杆从「压 RPM」改为「45s 首字截断 + 防雪崩冷却」
对 2–3 个 MegaSeek provider（`<megaseek-acct-1>`、`<megaseek-acct-2>`、`<megaseek-acct-3>`）统一执行：
```bash
for p in <megaseek-acct-1> <megaseek-acct-2> <megaseek-acct-3>; do
  # 核心杠杆：在 MegaSeek 80s 队列硬超时前主动掐断切号
  # 注意：勿设 <=30s，本机 100K 上下文正常首字 p50=21s、长尾 30-40s，设太短会误杀
  magpie provider first-token "$p" 45

  # 防护性护栏（避免本地并发打满 3 槽，但不依赖它解决上游 80s 429）
  magpie provider rpm "$p" 8
  magpie provider queue "$p" 1 3      # 显式短 QueueWait=3s，防止 NoQueue 下 rpmWait 默等 2m

  # 防止退避指数翻倍到 30m 把全部 2-3 个账号同时冻死
  magpie provider rest-cap "$p" 2m
done
```
> 同时按账号/Key 设置 `magpie provider account-concurrency <p> <key-id> 2` 与 `magpie provider sessions <p> 1`。

#### Step 2：路由组策略（保住 Prompt Cache，压低全灭空转）
- 组内仅保留单任务专用路由组，成员为 2–3 个 MegaSeek 账号：
  - `routing = fast` 或 `order`（**避免纯 `rotate` 轮询**，轮询会每次清零 100K Prompt Cache，让正常首字从 18s 恶化到 50s+ 并反向触发 `first-token=45s` 误杀）；
  - `stays = auto`（确认非 `strict`，429/超时后立即换号）；
  - `patience = 15s`（**不要设为默认 60s 或 240s**，避免全灭时在 magpie 内空转 3 分钟；也不要设 `off` 导致无兜底时直接把 429 甩给 OpenCode 触发 #57049 长 sleep）。

#### Step 3：接入 MultiCA 前的 3 项必做护栏
1. **单任务隔离**：确保同一时刻**绝不**让 Verifier 和 Dispatcher 并发共用这 2–3 个 MegaSeek 账号，更不要在桌面交互式 OpenCode 会话中同时共用同一账号池。
2. **核对 `multica-quota-recover.py` 退避行为**：若 OpenCode Agent 接入 MultiCA，建议在 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 中按 Runtime/Provider 区分短暂中转 429（短退避 2–5m）与 Codex/Antigravity 5h 额度耗尽（30m→60m），避免把 1 分钟瞬时拥堵放大成 30 分钟卡单。
3. **验证 `rpm` + `queue` 实测行为**：改完配置后立即用 `magpie route <id> --json` 抽检 3 条触发 429 或 `first-token` 超时的路由，确认无本地 2 分钟默等、无 `fail="local"` 误伤、无 80s 单 try。

---

## 4. 验证方案、盲测对照与止损退出门禁（Go / No-Go）

### 4.1 观测与验收命令
```bash
# 1. 导出改动前后统计（对比 429 率、透传失败率、p50/p90 耗时、ttft）
magpie usage --last 24h --csv

# 2. 抽检任意慢请求路由，确认不再出现 80s 单 try 或 180s+ 空转
magpie route <route_id> --json

# 3. 确认本机并发队列无积压
curl -s http://127.0.0.1:3425/v1/magpie/concurrency
```

### 4.2 分角色准入门禁（全部达标才可进入日常自动化）

| 检查项 | Dispatcher 准入门禁 | Verifier 准入门禁 |
| --- | --- | --- |
| 样本量 | 连续 10 次单任务（含正常派单 + 积压/阻断分支） | 连续 5 次真实 PR 审验 + **3 个历史 PR 盲测对照** |
| 成功率与透传 429 | 成功率 ≥ 95%，透传 429 导致任务失败 = **0** | 成功率 = **100%**，透传 429 导致任务失败 = **0** |
| 单任务总耗时 | ≤ 3 分钟 | ≤ 15 分钟（远低于 `agent_timeout=45m`） |
| 单轮延迟控制 | 无 80s 单 try，无 `agent_idle_watchdog=15m` 触发 | 无 80s 单 try，无 `agent_idle_watchdog=15m` 触发 |
| 质量与安全红线 | 0 次违背 Fail-Closed / 重复建单 / 误改标签 | **与 Codex Verifier 盲测对比：0 漏检高危红线**（凭据/越界/缺真实浏览器证据），决策卡片契约 100% 合规 |

### 4.3 止损红线（触发任一条即放弃纯 MegaSeek 多账号，切换路径 A）

1. **同源失效红线**：配置 `first-token=45s` 后，连续 2 个账号在同一路由内均超时/429 的比例 > **10%**；
2. **时效与稳定性红线**：Verifier 单任务耗时 > **25 分钟** 或单任务失败率 > **10%**；
3. **质量红线**：历史 PR 盲测中出现**任意 1 次**漏审模块 `AGENTS.md` 硬不变量或误放行 `VERIFIER_RESULT: PASS`；
4. **合规红线**：任一 MegaSeek 账号出现风控/封禁提示，立即停止多账号方案并全面切至路径 A（单账号 + 官方 API 兜底）或回退 Codex Runtime。

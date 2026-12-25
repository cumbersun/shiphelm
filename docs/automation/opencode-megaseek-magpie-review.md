# OpenCode + Magpie（MegaSeek + NVIDIA NIM + OpenCode Zen）接入 Dispatcher / Verifier 对抗性评审与本机实施方案

> 状态：**评审与待实施的本机开发方案（目标未正式上线）**  
> 锁定范围：**零付费 API**；仅使用 **MegaSeek + NVIDIA NIM + OpenCode Zen（OpenCode 自带免费源）** 三家免费厂商，经本机 `magpie 0.1.7338` 聚合成自定义号池，专供 **`ShipHelm Dispatcher` 与 `ShipHelm Verifier` 单任务执行**。  
> 关联文档：[MultiCA 自动化工作流方案](multica-workflow.md) · [Instabox 开发环境搭建手册](../instabox-dev-setup.md) · [仓库级硬不变量](../../AGENTS.md)

---

## 0. 评审总结论（TL;DR）

基于本机 `magpie 0.1.7338` 过去 72 小时真实运行日志与仓库自动化脚本（[dispatch.py](../../scripts/shiphelm/dispatch.py)、[multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py)）的交叉验证，在锁定「**MegaSeek + NVIDIA NIM + OpenCode Zen**」三家纯免费异源后的对抗性评审结论如下：

| 目标角色 | 工作负载画像 | 三家免费异源方案可行性 | 落地策略 |
| --- | --- | --- | --- |
| **Dispatcher（单任务）** | 3–8 轮、15K–40K 上下文；核心逻辑已由 `dispatch.py` 确定性实现 | **可行（推荐优先落地）** | 使用自定义号池 `group/free-dispatcher`（`MegaSeek → NVIDIA → OpenCode Zen`），配合 `first-token=40s` 与 `multica-quota-recover.py` 短退避改造 |
| **Verifier（单任务）** | 15–40 轮、80K–144K 长上下文；合入 `main` 前最后一道自动安全门禁 | **有条件可行（需先过盲测门禁）** | 使用自定义号池 `group/free-verifier`（同款 `DeepSeek V4.1 Flash` 跨 3 家算力集群串行），必须先通过 **80K+ 中途切源冒烟测试** 与 **3 个历史 PR 盲测比对（vs Codex，0 漏检）** 后再替代 Codex |

**核心架构决策（为什么是这三家串行，而不是纯堆 MegaSeek 账号）**：
1. 本机日志已证明，**「卡满 80 秒返 429」100% 是 MegaSeek 后端公共推理池算力排队 80s 硬超时（H1）**，在 0–3 RPM、1–2 并发时照样以 ~23% 路由概率发生，换同平台第 2/3 个 MegaSeek 账号仍在同一条堵车队列里。
2. **MegaSeek + NVIDIA NIM + OpenCode Zen 恰好都托管了 `DeepSeek V4.1 Flash`**。用 `magpie` 自定义路由组将三家串起并配置 **`first-token` 截断（40s/45s）**，既彻底打破单平台算力排队与同 IP 冷静，又因为底层尽量保持同模型家族，把多轮工具调用中途切源报 `400 schema` 错误的风险压到最低。

---

## 1. 本机实测铁证（问题基线）

本机 `magpie 0.1.7338`（搭配 `multica 0.17.1`，已识别 `antigravity, claude, codex, opencode` 四个 Runtime）过去 72h 真实流量取证结果（4 个 OpenCode 会话、121 条独立路由，账号名已脱敏）：

| 实测维度 | 本机真实数据 | 对方案设计的硬约束 |
| --- | --- | --- |
| 429 命中率 | 121 条路由中 **28 条（23.1%）** 撞 429；其中 **6 条（5.0%）** 最终透传 429 失败（最长 `180.4s`） | 仅靠重试无法兜住 20–40 轮长任务，必须有异源切走 |
| 429 单次耗时与归因 | 27 次失败 try 精准卡在 **`80,054–80,225 ms`**；全部 `fail="rate"`、`rejected=false`、`own_ms=28–48ms` | 100% 锁定 **H1（上游算力池排队 80s 硬超时）**，排除 H5 本地闸 |
| 429 发生时的真实负载 | 前 60 秒滚动 RPM 仅 **0～3 次/分**（多条为 0）；在途并发仅 **1～2**（多数为 1） | 远未触及单账号 10 RPM / 3 并发上限；多堆 MegaSeek 账号不能解决上游算力排队 |
| 同源双账号连环失败 | `03:26:00`（当天第 1 发）：`acct_1` 卡 `80.1s` 429 → 空闲 `acct_2` 紧接 `80.1s` 429 → 回切 `acct_1` 跑 `72.9s` 成功 = **`235.1s`** | 同平台多账号高度相关，无 `first-token` 截断时账号越多最坏等待越长（`80s × N`） |
| 真实上下文与首字延迟 | 200 成功请求 `input_tokens` **46K–144K（p50=108K）**；`ttft_ms` p50=**21.0s**；`cache_read > 0` 仅 **52.6%** | 切号会清零 100K 缓存（实测切号后首字升至 57–73s）；**`first-token` 绝不能设 ≤30s**，建议 Dispatcher `40s` / Verifier `45s` |
| 现有守护脚本联动陷阱 | [multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 对无重置时间的 429 默认退避 **`30m → 60m`** | MegaSeek 透传 429（无 `Retry-After`）会被误判为 5h 额度耗尽，冻结任务半小时 |

---

## 2. 三家免费厂商红队对比与多维度对抗性评审

### 2.1 三家锁定厂商能力与风险对照表

| 厂商（`magpie` 接入方式） | 官方限流与计费策略 | 推荐候选模型（以实时拉取目录为准） | 真实用户反馈与红队短板 | 号池角色定位 |
| --- | --- | --- | --- | --- |
| **MegaSeek**<br>（custom provider） | **10 RPM / 3 并发 / 100M tokens/天**（UTC 00:00 重置）；条款限「一人一账号」 | `deepseek-v4.1-flash`（200K 上下文） | 免费日额度最大，但公共推理池算力不足时直接内部排队 80s 吐 429（无 `Retry-After`）；同固定 IP 多账号存在封号风险 | **1 号主位**：平时优先白嫖 100M/天大额度，40s–45s 不出首字立刻切走 |
| **NVIDIA NIM**<br>（`magpie provider add nvidia -`） | 免信用卡，约 **~40 RPM**（按集群负载动态调整，不可申请提额），无 50 RPD 硬天花板 | **首选**：`deepseek-ai/deepseek-v4.1-flash`（与 MegaSeek 同款）<br>**备选**：`z-ai/glm-5.3-flash` / `glm-5.3`、`moonshotai/kimi-k3`、`qwen` Coder | 大厂算力池显著稳于小中转，40 RPM 对单任务（1–4 RPM）非常宽裕；原生支持 `tool_calls`。短板：高峰期偶发延迟波动；少数新 Key 偶发 `403`（需确认开发者账号已开启 Public API） | **2 号主力异源**：承接 MegaSeek 45s 超时与 429 溢出，打破单平台拥堵 |
| **OpenCode Zen / Console**<br>（`magpie provider add opencode-zen`，免 Key） | 无固定公开配额，按 **出口 IP 指纹 + 突发频率** 动态限流（magpie #3491 证实按 IP 限频） | **首选**：`DeepSeek V4.1 Flash Free`（官方标注零数据留存/不训练）<br>**备选**：`HY4 Flash Free`（~1M 上下文、零数据留存）及轻量 Flash 模型 | OpenCode 原生适配，**工具调用兼容性最好**、免 Key 零门槛。短板：高峰期或长循环易触发 `FreeUsageLimitError` / `Model unavailable`，且免费模型池会动态上下架 | **两处分工**：① 承担全部 `small_model`；② 作为 Dispatcher/Verifier **3 号二级兜底** |

---

### 2.2 六大维度对抗性评审（Red-Team Review）

#### 维度 1：故障隔离可行性（三家串联能否彻底消灭 3–4 分钟卡顿？）
- **正方主张**：MegaSeek 设 `first-token=45s` 后切 NVIDIA，再不行切 OpenCode Zen，最坏也能快速出结果。
- **红队攻击**：
  1. **三跳最坏延迟账**：如果 MegaSeek 45s 超时 → NVIDIA 高峰期也慢或 403 → OpenCode Zen 恰好撞 IP 限频，单轮仍可能耗时 `45s + 30s + 20s ≈ 95s`（仍比目前 235s 好很多，但不是「毫秒级」）。
  2. **缓存击穿引发二次超时风险**：当 MegaSeek 45s 切到 NVIDIA 时，100K 上下文缓存清零；若给 NVIDIA 也设过紧的 `first-token`（如 30s），冷启动重算 100K prompt 可能误触发 NVIDIA 超时。
- **对策**：**只对 MegaSeek 设紧 `first-token`（Dispatcher 40s / Verifier 45s）**；NVIDIA 与 OpenCode Zen 设更宽的 `first-token`（如 `75s–90s`），避免冷启动重算缓存时被误杀。

#### 维度 2：单任务耗时与成功率建模（对照 MultiCA 看门狗）
- 现行看门狗：`agent_timeout=45m`、`agent_idle_watchdog=15m`、`agent_tool_watchdog=15m`。
- **Dispatcher（3–8 轮、15K–40K）**：即使 MegaSeek 25% 轮次触发 40s 截断并由 NVIDIA 10–15s 接盘，单次任务总耗时约 **1.5–4 分钟**，几乎不可能触发任何看门狗。
- **Verifier（15–40 轮、80K–144K）**：30 轮中约 22 轮正常走 MegaSeek（×21s ≈ 7.7m），约 8 轮在 45s 处切 NVIDIA 接盘（×(45+25s) ≈ 9.3m），总耗时约 **12–18 分钟**（远低于 45m 上限），且因有 NVIDIA + OpenCode Zen 两层异源，透传 429 概率从纯 MegaSeek 的 ~78% 降至接近 **0%**。
- **红队警告**：前提是 **NVIDIA 账号的 Public API 权限正常且所选模型稳定支持 128K+ 输入**；若 NVIDIA 返回 403/400 导致实际只剩 MegaSeek + OpenCode Zen，Verifier 稳定性会明显下降。

#### 维度 3：跨厂商中途切源兼容性（400 Schema 报错风险）
- **红队攻击**：OpenCode 一轮工具调用会话内，中途从厂商 A 切到厂商 B，最容易因两家网关对 `reasoning_content`、`tool_calls` ID 或 `max_tokens` 字段的细微校验差异而直接抛 `400 Bad Request`。
- **对策**：
  1. **同款模型优先**：三家全部优先选 **`DeepSeek V4.1 Flash`**（或同系 OpenAI 兼容模型），把协议差异降到最小；
  2. **先做 80K+ 中途切源冒烟测试**（见 3.3 节），未测通前不进 Verifier 号池；
  3. 路由组保持 **`routing=order` + `stays=auto`**（平时黏住当前健康源保缓存，不乱跳），并设 **`context=smallest`** 防上下文越界。

#### 维度 4：MultiCA 看门狗与守护脚本冲突
- **`multica-quota-recover.py` 30m 误冻结（已代码确认）**：[scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 对无重置时间的 429 统一执行 `30m → 60m` 退避。接入 OpenCode 免费池前，必须把 `opencode` Runtime 的 429 退避独立为短退避（`2m → 5m → 10m`），与 Codex/Antigravity 5h 额度退避隔离。
- **OpenCode #57049 静默 sleep**：三家都不可用时，若 `patience=off` 直接把带长 `Retry-After` 的 429 透传给 OpenCode，会触发静默挂起并撞 `agent_idle_watchdog=15m`。因此组内 **`patience` 建议设为 `10s`**（而不是 `off` 或 `240s`）。

#### 维度 5：Verifier 模型审查质量（安全防线不能降级失守）
- **红队攻击**：`DeepSeek V4.1 Flash` 属于快/轻量模型，在 100K+ 上下文下审查多份 `AGENTS.md` 硬不变量（公开卫生红线、6 类凭据隔离、跨端契约锁点、前端禁止 JSDOM 渲染单测、人类决策卡片格式）的严谨度弱于 Codex。
- **硬底线**：Dispatcher 因有 [dispatch.py](../../scripts/shiphelm/dispatch.py) 确定性 Fail-Closed 兜底，可直接灰度；**Verifier 严禁未经盲测直接替掉 Codex**，必须拿 3 个历史真实 PR 做盲测对比（与 Codex Verifier 逐条对账），0 漏检高危红线才允许切换。

#### 维度 6：合规与多账号风险边界
- **MegaSeek 条款红线**：明文规定「One account per person」，且记录注册 IP 与每日 Key 请求 IP。
- **务实建议**：既然已经引入 **NVIDIA NIM + OpenCode Zen** 作为真异源兜底，**MegaSeek 侧优先收敛为单账号（或最多临时 2 账号过渡，不再扩到 3 账号）**——这样既把同 IP 团灭封号风险降到最低，又用真异源把 80s 拥堵风险彻底解耦。

---

## 3. 本机开发环境实施方案（仅 MegaSeek + NVIDIA NIM + OpenCode Zen）

### 3.1 三个自定义号池分层拓扑

```text
OpenCode（通过本机 magpie :3425 路由）
 ├── small_model（标题/摘要/轻量辅助，<8K 上下文）
 │    └── group/free-small
 │         └── 1. opencode-zen/<轻量免费模型>（彻底移出 MegaSeek，不抢 10 RPM / 3 并发）
 │
 ├── ShipHelm Dispatcher（3–8 轮，15K–40K 上下文）
 │    └── group/free-dispatcher（routing=order, stays=auto, patience=10s）
 │         ├── 1. MegaSeek（first-token=40s, rpm=8, account-concurrency=2, budget=95m/day）
 │         ├── 2. NVIDIA NIM（deepseek-ai/deepseek-v4.1-flash 或 z-ai/glm-5.3-flash）
 │         └── 3. OpenCode Zen（DeepSeek V4.1 Flash Free）
 │
 └── ShipHelm Verifier（15–40 轮，80K–144K 长上下文）
      └── group/free-verifier（routing=order, stays=auto, patience=10s, context=smallest）
           ├── 1. MegaSeek（first-token=45s, rpm=8, account-concurrency=2, budget=95m/day）
           ├── 2. NVIDIA NIM（deepseek-ai/deepseek-v4.1-flash；备选 kimi-k3 / glm-5.3）
           └── 3. OpenCode Zen（DeepSeek V4.1 Flash Free；备选 HY4 Flash Free）
```

---

### 3.2 本机 `magpie 0.1.7338` 配置步骤（模板命令，密钥均交互输入）

> 所有 `<placeholder>` 按本机 `magpie providers` / `magpie models` 实际输出替换；严禁将真实 Key、账号邮箱写入脚本或仓库。

#### Step 1：接入 OpenCode Zen 与 NVIDIA NIM，核对真实模型 ID
```bash
# 1. 接入 OpenCode 自带免费源（免 Key）
magpie provider add opencode-zen

# 2. 接入 NVIDIA NIM（终端交互输入 nvapi-... Key，不进命令历史）
magpie provider add nvidia -

# 3. 核对三家实际拉取到的精确 provider/model ID（后续建组以此为准）
magpie providers
magpie models | grep -iE 'megaseek|nvidia|opencode-zen'
```

#### Step 2：配置三家 provider 级护栏与 `first-token` 截断
```bash
# --- A. MegaSeek（核心：45s 截断 80s 上游排队 + 三项官方红线护栏）---
# 若保留 2 个账号过渡，对第二个账号重复相同命令；推荐最终收敛为单账号合规运行
magpie provider first-token <megaseek-acct-1> 45
magpie provider rpm <megaseek-acct-1> 8
magpie provider queue <megaseek-acct-1> 1 2        # 显式 2s 等待上限，防 rpmWait 默等 2m
magpie provider sessions <megaseek-acct-1> 1
magpie provider rest-cap <megaseek-acct-1> 2m      # 防止退避指数拉长到 30 分钟
magpie provider budget <megaseek-acct-1> day 95m tokens --cache-reads
magpie provider account-concurrency <megaseek-acct-1> <key-id> 2

# --- B. NVIDIA NIM（放宽首字超时容忍 100K 冷启动重算，限制在 40 RPM 内）---
magpie provider first-token nvidia 80
magpie provider rpm nvidia 30
magpie provider queue nvidia 1 3
magpie provider rest-cap nvidia 2m

# --- C. OpenCode Zen（末级免费兜底，快速失败避免拖死）---
magpie provider first-token opencode-zen 60
magpie provider queue opencode-zen 1 2
magpie provider rest-cap opencode-zen 2m
```

#### Step 3：创建三个自定义号池（对外统一模型名）
```bash
# 1. 轻量辅助池（专供 OpenCode small_model）
magpie group add "free-small" \
  models=opencode-zen/<zen-light-free-model> \
  routing=order stays=auto

# 2. Dispatcher 专用池（OpenCode 选用 group/free-dispatcher）
magpie group add "free-dispatcher" \
  models=<megaseek-acct-1>/deepseek-v4.1-flash,nvidia/<nvidia-deepseek-or-glm-model>,opencode-zen/<zen-deepseek-free-model> \
  routing=order stays=auto

# 3. Verifier 专用池（OpenCode 选用 group/free-verifier）
magpie group add "free-verifier" \
  models=<megaseek-acct-1>/deepseek-v4.1-flash,nvidia/<nvidia-deepseek-model>,opencode-zen/<zen-deepseek-free-model> \
  routing=order stays=auto

# 统一限制 Verifier 号池上下文为成员最小值，防切源越界 400/413
magpie group set free-verifier context=smallest

# 可选：隐藏零散底层模型，避免选错
# magpie group set free-dispatcher listed=no
# magpie group set free-verifier listed=no
```
> **组级 `Patience` 核对**：通过 `magpie group show free-dispatcher` / `magpie group show free-verifier` 或 magpie Web/GUI（`magpie web` → Routing → 组编辑 → Advanced → Every member busy）将两组的 `Patience` 设为 **`10s`**（确认在顶层生效，不做多层嵌套以规避 #2410）。

---

### 3.3 接入 MultiCA 前必做的 3 项本地准备

1. **OpenCode 配置拆分 `small_model`**：
   - 将 OpenCode 主模型按角色分别指向 `group/free-dispatcher` / `group/free-verifier`，同时把 `small_model` 指到 `group/free-small`，避免标题/摘要/压缩消耗 MegaSeek 额度与并发槽。
2. **80K+ 上下文中途切源冒烟测试（上线 Verifier 前必做）**：
   - 手动跑 1 次 NVIDIA 单点连通测试（排除新 Key `403`）；
   - 在一个积累到 >80K 上下文的 OpenCode 会话中，连续验证 `MegaSeek → NVIDIA` 与 `NVIDIA → OpenCode Zen` 中途切源续跑多轮工具调用，确认 **0 次 `400/403/413` 协议报错**。
3. **改造 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 退避隔离**：
   - 将 `opencode` Runtime 的 429 失败与 Codex/Antigravity 5h 额度耗尽解耦：前者采用短退避（`2m → 5m → 10m`），后者维持 `30m → 60m`，防止偶发透传 429 造成任务误冻结半小时。

---

## 4. 验证方案、盲测对照与止损退出门禁（Go / No-Go）

### 4.1 观测与抽检命令
```bash
# 1. 对比改动前后 429 率、透传失败率、各厂商分流比例、p50/p90 耗时与 ttft
magpie usage --last 24h --csv

# 2. 抽检任意触发切源的慢请求，确认：
#    - MegaSeek try 在 ~45s 处被 first-token 截断（不再出现 80s 单 try）
#    - 切到 nvidia / opencode-zen 后首跳即 200 成功、无 400/403
magpie route <route_id> --json

# 3. 检查实时并发队列无积压
curl -s http://127.0.0.1:3425/v1/magpie/concurrency
```

### 4.2 分角色准入门禁（全部达标才可进入日常自动化）

| 检查项 | `ShipHelm Dispatcher` 准入门禁 | `ShipHelm Verifier` 准入门禁 |
| --- | --- | --- |
| 样本量 | 连续 10 次单任务（覆盖正常派单 + Fail-Closed 阻断） | 连续 5 次真实 PR 审验 + **3 个历史 PR 盲测对照（vs Codex）** |
| 成功率与透传 429 | 成功率 ≥ 95%，透传 429 致失败 = **0** | 成功率 = **100%**，透传 429 致失败 = **0** |
| 跨源切换兼容性 | 切 NVIDIA / OpenCode Zen 400/403 报错 = **0** | 80K–144K 上下文中途切 NVIDIA / OpenCode Zen 400/403/413 = **0** |
| 单任务总耗时 | ≤ 3 分钟 | ≤ 15 分钟（远低于 `agent_timeout=45m`） |
| 单轮延迟控制 | 无 80s 单 try，无 `agent_idle_watchdog=15m` 触发 | 无 80s 单 try，无 `agent_idle_watchdog=15m` 触发 |
| 质量与安全红线 | 0 次违背 Fail-Closed / 重复建单 / 误改标签 | **盲测 0 漏检高危红线**（凭据/越界/缺真实浏览器证据），决策卡片契约 100% 合规 |

### 4.3 止损与回退红线

1. **单源异常踢出**：若 `nvidia` 频繁 403/超 60s 无响应，或 `opencode-zen` 免费模型下架/高频 IP 限频，立即用 `magpie group set <id> models-=<model>` 摘除故障成员，防止拖慢整条链路；
2. **时效止损**：开启三家异源后若 Verifier 单任务仍频繁 >25 分钟或失败率 >10%，停止用于 Verifier，仅保留给 Dispatcher；
3. **质量止损**：历史 PR 盲测中出现**任意 1 次**漏审模块 `AGENTS.md` 硬不变量或误判 `VERIFIER_RESULT: PASS`，保持 `ShipHelm Verifier` 留在 Codex Runtime，仅将 `ShipHelm Dispatcher` 迁至 `group/free-dispatcher`。

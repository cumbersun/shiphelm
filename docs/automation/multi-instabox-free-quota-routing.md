# 多 Instabox 扩展免费 Provider 额度：调研结论与目标架构

> 状态：**调研结论与目标方案（未实施）**。本文只记录已核实的事实、架构判断与待验证门禁；实现前需按第 6 节逐项验收。
> 关联文档：[Instabox 开发环境搭建手册](../instabox-dev-setup.md) · [MultiCA 自动化工作流](multica-workflow.md) · [仓库级硬不变量](../../AGENTS.md)

---

## 1. 背景与目标

ShipHelm 的自动化 Dispatcher / Verifier / Worker 依赖免费模型额度，当前单机运行时常遇到免费额度不足或上游算力排队导致的 429。设想是：

1. 用**多台 Instabox 开发机**分散免费 provider 的请求来源（不同出口 IP、不同账号/Key），降低单 IP 限流与同池排队；
2. 复用现有开发环境（Docker 中间件、语言工具链、Agent CLI、MultiCA daemon、magpie 网关），不为每台新机重搭环境；
3. 让 MultiCA 按负载或额度健康度把任务动态派到不同 Runtime。

---

## 2. 本机实测事实

| 项目 | 实测结论 | 影响 |
| --- | --- | --- |
| 出口网络 | 单台 Instabox 出站走托管机房 IP；本机无法从内部确认多台机器是否共享同一 NAT 出口 | 必须开两台机器实测 `curl https://api.ipify.org` 是否不同，否则“多 IP 分散额度”前提不成立 |
| MultiCA Runtime 注册 | 每台机器起一个 `multica daemon` 就新增一组 `local` Runtime（codex / opencode / antigravity / claude），`multica runtime list` 可直接看到多组 | 多机无需改 MultiCA 服务端 |
| Runtime 绑定方式 | 每个 Agent 固定绑定一个 `runtime_id`；`multica agent copy --runtime-id` 可复制 Agent 到另一 Runtime | 多机需要“每机一套 Agent”或把 Agent 迁到目标 Runtime |
| 动态选路能力 | `multica` CLI 与 Workflow handoff 中没有“按负载/额度自动切换 Runtime”的内置能力（Workflow 每个状态写死一个 handler） | 动态派单必须由仓库侧的 `dispatch.py` 实现 |
| 现有派单脚本 | [`dispatch.py`](../../scripts/shiphelm/dispatch.py) 按名称查找唯一的 Worker / Verifier Agent，按单个 Agent 的 `max_concurrent_tasks` 计算容量；创建 MultiCA Issue 后靠 Workflow 的固定 handler 触发 | 要支持多机，需改为枚举多个同角色 Agent 并按容量/健康度选择 |
| 额度恢复守护 | [`multica-quota-recover.py`](../../scripts/shiphelm/multica-quota-recover.py) 把 `runtime_id` 映射为 provider | 多机后需按 `(runtime_id, agent)` 分别判断额度恢复，避免一台失败牵连全部 |
| 本机磁盘 | `/data` 已用约 19 GiB / 20 GiB，快照会打包整块 `/data` | 快照前必须瘦身（worktree、缓存、临时目录）或改用 root-only 快照并重新部署 `/data` |
| 本机 API 凭据 | 当前环境无 `INSTABOX_API_KEY`，无法在本机执行 `instabox snapshot save / ls / create --snapshot` | 快照命令需在已登录的终端执行，或为机器配置具备快照/镜像权限的 API Key |

---

## 3. 关键结论

1. **免费额度通常绑定账号/Key，不绑定机器**。多开 Instabox 只增加并发与不同出口 IP，不会增加同一账号的额度；要获得额外额度，每台机器必须使用独立的 provider 账号或 Key。
2. **出口 IP 是否独立决定“多 IP 分散”是否有效**。同宿主机上的机器可能共用一个 NAT 出口；只有快照创建落到其他宿主机（或 `instabox fork` 明确离开源宿主机）时才可能拿到不同出口 IP，必须实测确认。
3. **MultiCA 不具备内置的负载/额度路由**，但提供了足够的积木：多 Runtime、`runtime activity` / `runtime usage`、`runtime concurrency`、`agent copy --runtime-id`、`issue assign --to`。
4. **Instabox 快照可以完整复制开发环境**：保存后会带上 root 盘与 `/data`（HOME 所在盘），新机通过 `create --snapshot` 直接得到相同工具链、daemon 配置与 Docker 镜像，无需重复搭建。
5. **快照会原样复制账号与身份凭据**。这既是省事之处，也是多机方案最大的风险点：若不清理或替换，新机与源机共用同一批 provider 账号/Key、同一 MultiCA daemon 身份，既不能带来新额度，还可能触发同 IP 多账号风控或 daemon 身份冲突。

---

## 4. Instabox 快照与克隆能力对照

| 能力 | 命令 | 是否包含 `/data`（HOME） | 说明 |
| --- | --- | --- | --- |
| 保存快照 | `instabox snapshot save <box> --name <name>` | 是（默认） | 运行中的机器支持在线保存；`--root-only` 只存 root 盘 |
| 用快照建新机 | `instabox create --name <new> --snapshot <name>` | 是 | 新机可调度到任意可用宿主机，是“换出口 IP”的主要路径 |
| 同机快速克隆 | `instabox fork <box> --name <new> [--count N]` | 是 | 在源机器所在宿主机做写时复制，秒级启动，不复制内存与进程；大概率与源机同出口 |
| 从 OCI 镜像建快照 | `instabox snapshot import <image> --name <name>` | 否（root-only） | 适合发布干净基线，不适合直接保留 `/data` 中的交互环境 |
| 原地回滚 | `instabox restore <box> --snapshot <name>` | 是 | 恢复后自快照以来的磁盘改动丢失 |

配额与边界（Free 计划）：快照数量上限约 5 个；快照包含磁盘上的工具登录态与敏感凭据，按敏感材料对待，不得共享或提交。快照只保存磁盘状态，不保存运行中的进程与内存。

---

## 5. 目标架构（待实现）

### 5.1 机器与环境复制

1. 在源机完成环境搭建并清理敏感内容后保存基线快照。
2. 新机通过 `create --snapshot` 创建，再用一次性 `--setup-file`（不超过 64 KB）完成“去个性化”：
   - 替换 provider 账号/Key（每个实例独立账号或独立 Key）；
   - 清理或重置 MultiCA daemon 身份并按新机器名重新注册；
   - 清理 worktree、运行日志与临时目录。
3. 新机启动时校验：出口 IP、Docker 中间件、`multica daemon status`、`magpie` 网关健康。

### 5.2 每机一套 Agent + 仓库侧动态选路

1. 每台机器向 MultiCA 注册自己的 Runtime，并用 `multica agent copy <源 Agent> --runtime-id <目标 Runtime>` 生成同角色的 Worker / Verifier / Dispatcher 副本（`custom_env`、`mcp_config` 等机密字段不会随复制带过去，需要重新注入）。
2. 改造 [`dispatch.py`](../../scripts/shiphelm/dispatch.py)：
   - 枚举所有同角色 Agent，而不是按名称取唯一一个；
   - 用 `runtime activity` / `runtime usage` / 最近一次额度错误（429、`provider_capacity_or_rate_limit`）作为健康度信号，结合 `max_concurrent_tasks` 与活跃 Run 数选目标；
   - 创建或分配 Issue 时通过 `multica issue assign --no-start --to <agent>` 指向选中的 Agent，再切状态触发。
3. 改造 [`multica-quota-recover.py`](../../scripts/shiphelm/multica-quota-recover.py)：额度状态按 `(runtime_id, agent)` 维护，各自独立退避与重跑。
4. 用 `multica runtime concurrency <runtime-id> <n>` 与 Agent 的 `--max-concurrent-tasks` 控制单机并发，避免触发 Free 计划长时运行冷却。

---

## 6. 落地前门禁与风险

| 风险 / 门禁 | 必须验证的内容 | 不通过时的处理 |
| --- | --- | --- |
| 出口 IP 是否独立 | 创建两台机器分别查出口 IP，确认不相同 | 若相同则“多 IP 分散免费额度”不成立，方案降级为纯并发扩容 |
| 账号合规与风控 | 确认所选免费 provider 的服务条款是否允许单人多账号、多机分散使用 | 不允许时不得采用多账号方案，只使用独立 Key 的合法额度 |
| 快照瘦身 | 保存前确认 `/data` 容量足够、临时文件与 worktree 已清理 | 先瘦身或用 `--root-only` 并重建 `/data` |
| 快照凭据残留 | 快照不得带入其它机器的登录态、daemon 身份或错误账号 Key | 用 `--setup-file` 在首启时替换并清理 |
| 同池排队不等于 IP 限流 | 区分“上游算力池 80s 排队 429”与“本机 IP 限频 429” | 同池排队时换 IP 无效，只能换 provider 或加截断超时 |
| 多 Agent 派单一致性 | 派单、打回、通知都路由到同一套 Agent，避免重复或孤儿 Run | 先在单机双 Runtime 上验证选路逻辑，再扩到多机 |

---

## 7. 未验证项与后续步骤

- [ ] 两台机器出口 IP 对比（需可用的 Instabox API Key 或在已登录终端操作）。
- [ ] 源机 `/data` 瘦身后保存基线快照，验证新机 `create --snapshot` 能正常启动 Docker、MultiCA daemon 与语言工具链。
- [ ] 验证新机首启替换 MultiCA daemon 身份、provider 账号/Key 后，不与源机互相干扰。
- [ ] 验证 `multica agent copy --runtime-id` 生成的副本可被 `dispatch.py` 选中并被 Workflow 正确触发。
- [ ] 在 `dispatch.py` 中实现选路逻辑并补充对应单元测试（沿用现有逻辑测试路径，不发真实请求）。

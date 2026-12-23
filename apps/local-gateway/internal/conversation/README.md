# Local CLI Conversation

本目录承载冻结契约中的 Gateway 本地 CLI 会话增量模块，不改变既有 Gateway 命令和端点。

## 子模块

- `provider/`：Provider 名称、CLI/PATH 探测、安全 argv 构造与真实 Codex app-server JSON-RPC Adapter。
- `device/`：一次性设备绑定与 macOS Keychain 长期凭证边界。
- `browserws/`：严格 Origin、直接 Run 订阅、SQLite 补发与 history_gap；无需浏览器访问 Token，浏览器断开不影响 Run。
- `platformclient/`：Gateway 主动 Platform WebSocket、hello/reconcile、dispatch、Skill 解析与 Outbox 上传。
- `skillcache/`：本轮显式选择的 Skill Hub ZIP 包缓存与安全解压，不执行安装脚本、不修改个人技能目录。
- `store/`：SQLite WAL、ActiveRunLedger、Event Outbox、workspace 私有映射与摘要校验 Skill 缓存。
- `supervisor/`：Store-first Run 编排、同会话串行、全机并发、独立进程组 Stop。隔离 Codex 环境恢复失败时不自动重建上下文。
- `testkit/fakecli/`：Codex、Cursor、Claude 三种协议的可复用 Fake CLI；可由 `cmd/fake-provider-cli` 作为真实子进程启动。

## 边界

- Provider Adapter 不访问 Backend 或数据库，只通过统一事件出口报告结果。
- Prompt 不进入 argv；所有进程均通过 `exec.CommandContext(name, args...)` 启动。
- localhost WebSocket 仅授予订阅权限，独立于旧 Gateway CORS；文件 API 不在当前阶段范围内。

## Codex 运行环境隔离（2026-10-10）

- Gateway 按 Backend URL、平台用户 ID、Gateway ID 生成稳定作用域，使用用户主目录下 `.gcdx/<作用域哈希>` 作为子进程 `CODEX_HOME`。不改变工作目录，不修改桌面端环境变量。
- 不迁移个人 Codex 的 sessions、SQLite 索引和 writer locks；清除继承的 SQLite 路径覆盖。目录要求当前系统用户所有、权限 0700，并检查 macOS socket 路径长度。
- 初始化时读取个人 `CODEX_HOME/config.toml`（未设置时为 `.codex/config.toml`），生成独立配置，保留模型/服务商配置并解析已支持的相对配置路径；不修改个人配置。不导入个人会话历史。
- 文件登录凭证通过 `auth.json` 软链接复用。保留 `keyring/auto` 配置，不导出 Keychain 或强制降级认证方式；Keychain 在不同 home 下是否可用需真实环境验证，无法登录时应在对应独立环境完成登录，不能回退个人会话目录。Codex 若替换凭证软链接，独立凭证文件会保留，后续个人登录变化不保证同步。
- 平台会话 ID 对应私有本地归属标记和操作系统文件锁。同会话跨进程不能并发写入；归属标记在 Gateway 重启后保留，锁在 Codex 子进程结束后释放。
- 旧测试会话历史保留。已有 provider session 但没有当前隔离环境归属标记时，执行明确提示新建会话；恢复失败不会悄悄创建新线程丢失上下文。
- 仅替换 Gateway 可执行文件并重启后生效；无需迁移数据库。工作目录、产物、图片和平台注入的 Skills/Agent 协议不变。
- 这是同一个系统用户下的运行状态隔离，不是操作系统用户间的安全沙箱。

### 本次定向验证

已先运行新增隔离测试并观察到缺少实现的失败，再实现并运行：

```bash
go test ./internal/conversation/provider ./internal/conversation/supervisor ./internal/server -run 'TestScopedCodex|TestCodex|TestSupervisor' -count=1
go test -race ./internal/conversation/provider ./internal/conversation/supervisor
go build -o /tmp/codriver-gateway-isolation-check .
```

测试使用临时目录、虚构凭证和 Fake app-server 子进程，覆盖作用域隔离、登录链接、可信子进程环境、旧会话拒绝、归属持久化、并发锁、禁止静默重建，以及已有停止/进程回收测试。未运行全量测试、未替换运行中的服务，尚未进行真实桌面端与新 Gateway 同时执行的联调。

## 完整 Skill 包（2026-10-10）

- 按执行工具选用安装器：Codex 缓存在 `.gcdx/<账号设备作用域>/skill-cache/<包标识哈希>/`，Cursor 缓存在 `.gcursor/<账号设备作用域>/skill-cache/<包标识哈希>/`。Cursor 不依赖 Codex 适配器；公共 skillcache 复用下载与校验。哈希包含 Skill ID、版本和 ZIP SHA-256。同作用域跨会话复用，版本或内容更新并存，不覆盖旧包。
- Backend 固定 Run 的包对象 ID/版本/摘要；Gateway 通过带 Run ID 的 `skill.resolve` 获得临时签名 URL，下载后核对摘要。队列中不保存会过期的 URL。
- 只向当前 app-server 子进程调用 `skills/extraRoots/set` 注册所选目录，并用 `turn/start` 原生 `skill` 输入传入名称与 SKILL.md 路径；整个缓存不注册为全局技能，不能加载时不回退正文。
- 包 ZIP 上限 20 MiB，展开上限 100 MiB/2000 项，SKILL.md 上限 128 KiB；拒绝绝对路径、越界、软链接、重复路径、非普通文件，要求一个带 name/description 的 SKILL.md。下载必须 HTTPS，安装本身不运行脚本。
- 每作用域缓存上限 500 MiB；成功包只读（保留脚本执行位），脚本输出应写工作目录，无自动删除。失败临时目录立即清理，容量不足明确报错，不自动淘汰可能被执行中的请求使用的包。人工清理前停止相关执行并恢复目录写权限；缓存内容变化后拒绝复用。
- 需要更新 Backend/前端/Gateway，Codex CLI 须支持 `skills/extraRoots/set`。旧任务详情安装链路不变。该路径隔离不是 OS 安全沙箱，脚本执行权限仍沿用已有 Codex 策略。

### 历史模块验证命令

```bash
cd apps/local-gateway
GOCACHE=/tmp/gateai-aicp-go-cache go test ./internal/conversation/... ./cmd
```

## Nexus MCP（2026-10-23）

Gateway 认证成功后异步补齐各 CLI 缺失的个人 Nexus MCP 配置；已有配置（含禁用和测试环境）不覆盖，已绑定设备不重新绑定，补配失败不阻塞会话。插件流程不变。三种 CLI 每轮读取各自的个人 MCP 配置，保留会话存储隔离及单次审批，不导入个人自动允许规则。开源 Profile 下 Nexus 属于 B 组企业集成默认关闭，详见根 [AGENTS.md](../../../../AGENTS.md)。

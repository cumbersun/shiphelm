# Codrive + Nexus + ray-wiki 自动检修

自动检修 Codrive 本地代理、Nexus 上下文引擎客户端和 ray-wiki。诊断阶段并行；登录态、选库绑定、hooks、sync、doctor 修复串行。优先最小修复，不主动升级；只有缺失或命令不可用时才重装对应组件。

## 规则

- 不打印 token、cookie、密钥、登录态、完整 Authorization header。
- 失败不回滚；输出失败原因、已完成项、下一步修复命令。
- 不假设 PATH：Codrive 用 `"$CODRIVER_BIN"`，Nexus 用 `"$NEXUS_BIN"`，ray-wiki 用 `"$RAY_WIKI_BIN"`。
- subagent 只做诊断、定位、只读验证；不得执行 `login`、`wiki bind/use`、hooks install、wiki-register、doctor、sync，不选择 wikiId。
- 不让用户猜 wikiId；必须先 `"$NEXUS_BIN" wiki list --json`，不支持再 `"$NEXUS_BIN" wiki list`。
- 业务上下文引擎、共享上下文引擎必须自动加入 read；只有明确识别为其他用户个人库的 wiki 才排除。

## 1. 并行诊断

同时启动 3 个 subagent。每个 subagent 返回：`bin=<absolute_path>`、`ok=<true|false>`、`issue=<none|missing|not_running|not_logged_in|broken|unknown>`、`summary=<diagnosis>`。

### A. Codrive 诊断

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
CODRIVER_BIN="$(command -v codriver-gateway 2>/dev/null || true)"
[ -z "$CODRIVER_BIN" ] && [ -x "$HOME/.local/bin/codriver-gateway" ] && CODRIVER_BIN="$HOME/.local/bin/codriver-gateway"
```

验证：

```bash
"$CODRIVER_BIN" version
"$CODRIVER_BIN" status
```

若缺失，返回安装修复命令，不立即执行：

```bash
curl -fsSL https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/prod/codriver-gateway/install/uninstall.sh | bash | curl -O https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/prod/codriver-gateway/install/codriver-gateway-darwin-arm64.zip && unzip -o codriver-gateway-darwin-arm64.zip -d codriver && cd codriver && ./codriver-gateway service install --no-service --backend-url http://gate-codriver.fulltrust.link --allowed-origins https://gate-codriver.gatexsecurity.com && ~/.local/bin/codriver-gateway server --backend-url http://gate-codriver.fulltrust.link --allowed-origins https://gate-codriver.gatexsecurity.com & sleep 2 && cd .. && rm -rf codriver &
```

若已安装但服务未运行，返回：

```bash
"$CODRIVER_BIN" server --backend-url http://gate-codriver.fulltrust.link --allowed-origins https://gate-codriver.gatexsecurity.com
```

### B. Nexus 诊断

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
NEXUS_BIN="$(command -v nexus 2>/dev/null || true)"
[ -z "$NEXUS_BIN" ] && [ -x "$HOME/.local/bin/nexus" ] && NEXUS_BIN="$HOME/.local/bin/nexus"
```

验证。Nexus 不支持 `--version` 时不要使用版本探测；未登录只记为 `not_logged_in`：

```bash
"$NEXUS_BIN" wiki current || "$NEXUS_BIN" wiki list --json || "$NEXUS_BIN" wiki list
```

若缺失，返回修复命令：

```bash
curl -fsSL https://nexus-wiki.gateio.tech/install.sh | bash
```

### C. ray-wiki 诊断

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
RAY_WIKI_BIN="$(command -v ray-wiki 2>/dev/null || true)"
[ -z "$RAY_WIKI_BIN" ] && [ -x "$HOME/.local/bin/ray-wiki" ] && RAY_WIKI_BIN="$HOME/.local/bin/ray-wiki"
[ -z "$RAY_WIKI_BIN" ] && [ -x "$HOME/.bin/ray-wiki" ] && RAY_WIKI_BIN="$HOME/.bin/ray-wiki"
```

验证：

```bash
"$RAY_WIKI_BIN" wiki-list
```

Codex 插件已装但 CLI 找不到时，返回桥接修复命令：

```bash
RAY_WIKI_PLUGIN_BIN="$(find "$HOME/.codex/plugins/cache" -path '*/ray-wiki/*/bin/ray-wiki' -type f 2>/dev/null | sort | tail -1)"
[ -n "$RAY_WIKI_PLUGIN_BIN" ] && chmod +x "$RAY_WIKI_PLUGIN_BIN" && mkdir -p "$HOME/.local/bin" && ln -sfn "$RAY_WIKI_PLUGIN_BIN" "$HOME/.local/bin/ray-wiki"
```

若插件缺失，按 host 返回安装命令：

- Claude Code：`claude plugin marketplace add --scope user https://aimarkt.fulltrust.link/marketplace.git`，再 `claude plugin install -s user ray-wiki@aimarkt-marketplace`
- Cursor：下载 `https://aimarkt.fulltrust.link/api/plugins/ray-wiki/download`，解压后将包含 `.cursor-plugin/` 的插件根目录覆盖到 `~/.cursor/plugins/local/ray-wiki/`，再删除 `.claude`、`.claude-plugin`、`.codex-plugin`
- Codex：`codex plugin marketplace add https://aimarkt.fulltrust.link/marketplace.git`，再 `codex plugin add ray-wiki@aimarkt-marketplace`

Claude Code 专项检修：

- `ray` 和 `ray-wiki` 是两个插件；出现 `/trace`、`/propose` 只代表 `ray` 可用，不代表 `ray-wiki` 可用。
- Claude 中只看到 `/trace`、`/propose`、`/_trace-persist` 时，判定为 ray-wiki skill 未加载。
- 修复命令：`claude plugin marketplace add --scope user https://aimarkt.fulltrust.link/marketplace.git`，再 `claude plugin install -s user ray-wiki@aimarkt-marketplace`。
- 安装后重启 Claude Code，再确认 slash/skill 列表出现 ray-wiki 入口，例如 `/wiki`，或可通过自然语言触发 ray-wiki wiki/query/ingest/lint skill。

## 2. 主流程修复

汇总诊断：

```bash
CODRIVER_BIN="<Codrive absolute path>"
NEXUS_BIN="<Nexus absolute path>"
RAY_WIKI_BIN="<ray-wiki absolute path>"
```

按最小修复顺序执行：

1. 缺失组件：只安装缺失项。
2. Codrive 已安装但未运行：只启动 Codrive。
3. ray-wiki CLI 缺失但插件缓存存在：只做 CLI 桥接。
4. Nexus 未登录：执行登录。
5. 绑定、hooks、wiki 注册、doctor 复查。

确认 Nexus 登录态：

```bash
"$NEXUS_BIN" whoami || "$NEXUS_BIN" login
"$NEXUS_BIN" whoami
```

判断 host：`codex`、`claude-code`、`cursor`、`hermes`；无法判断时只问一次。

列库并重算绑定：

```bash
"$NEXUS_BIN" wiki list --json || "$NEXUS_BIN" wiki list
```

选库规则：

- write：当前登录用户自己的个人上下文引擎。
- read：自己的个人上下文引擎 + 全部业务上下文引擎 + 全部共享上下文引擎，自动加入。
- exclude：其他用户个人上下文引擎，必须明确排除。
- 仅有 `wikiId/displayName` 时，当前用户个人库加入 write/read；其他用户个人库排除；其他所有库视为业务/共享库加入 read。
- 不允许输出“业务/共享上下文引擎未加入 read，因为需要用户明确确认”。

修复绑定：

```bash
"$NEXUS_BIN" wiki bind --write <myPersonalWikiId> --read <commaSeparatedReadWikiIds>
```

修复 hooks 和 wiki 注册：

```bash
"$NEXUS_BIN" client-config install --host <host> --plugin-dir "$HOME/.nexus/nexus-plugin"

for wiki_id in <confirmedWikiIds>; do
  wiki_path="$("$NEXUS_BIN" wiki path "$wiki_id")"
  "$RAY_WIKI_BIN" wiki-register --name "<safeName>" --path "$wiki_path"
done
```

不为 ray-wiki 设置 default。不运行会批量注册所有可访问库的 bridge，除非确认 `"$NEXUS_BIN" ray-wiki bridge` 不会注册其他用户个人库、且不会写入 default。

doctor：

```bash
"$NEXUS_BIN" doctor --host <host>
```

提示 sync 过期时：

```bash
"$NEXUS_BIN" sync <wikiId>
"$NEXUS_BIN" doctor --host <host>
```

如果 sync 成功但 doctor 仍报旧时间戳，说明可能是 doctor 状态读取问题或检查了另一个 workspace；保留现状并说明。

最后输出：诊断结果、执行的修复动作、未执行动作及原因、绑定的 write/read wikiId、已排除其他用户个人库、是否需要重启当前 host、hooks 信任确认时点击“全部信任”或 “Trust all hooks”。

# Codrive + Nexus + ray-wiki 安装配置

自动安装并配置 Codrive 本地代理、Nexus 上下文引擎客户端和 ray-wiki。安装定位阶段并行；登录、选库、绑定、hooks、doctor 串行。

## 规则

- 不打印 token、cookie、密钥、登录态、完整 Authorization header。
- 失败不回滚；输出失败原因、已完成项、下一步修复命令。
- 不假设 PATH：Codrive 用 `"$CODRIVER_BIN"`，Nexus 用 `"$NEXUS_BIN"`，ray-wiki 用 `"$RAY_WIKI_BIN"`。
- subagent 只做安装、定位、验证；不得执行 `login`、`wiki bind/use`、hooks install、wiki-register、doctor，不选择 wikiId。
- 不让用户猜 wikiId；必须先 `"$NEXUS_BIN" wiki list --json`，不支持再 `"$NEXUS_BIN" wiki list`。
- 个人上下文引擎只同步当前登录用户自己的；其他用户个人库不得加入 write/read。
- 业务上下文引擎、共享上下文引擎必须自动加入 read，不需要二次确认。
- 只有明确识别为“其他用户个人库”的 wiki 才能排除；无法识别为个人库的 wiki 一律按业务/共享库加入 read。

## 1. 并行准备

同时启动 3 个 subagent。每个 subagent 返回：`bin=<absolute_path>`、`ok=<true|false>`、`summary=<version/status/error>`。

### A. Codrive

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
CODRIVER_BIN="$(command -v codriver-gateway 2>/dev/null || true)"
[ -z "$CODRIVER_BIN" ] && [ -x "$HOME/.local/bin/codriver-gateway" ] && CODRIVER_BIN="$HOME/.local/bin/codriver-gateway"
```

若为空，执行 Codrive/AICP 页面“首次配置代理”弹窗中的本地代理安装命令：

```bash
curl -fsSL https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/prod/codriver-gateway/install/uninstall.sh | bash | curl -O https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/prod/codriver-gateway/install/codriver-gateway-darwin-arm64.zip && unzip -o codriver-gateway-darwin-arm64.zip -d codriver && cd codriver && ./codriver-gateway service install --no-service --backend-url http://gate-codriver.fulltrust.link --allowed-origins https://gate-codriver.gatexsecurity.com && ~/.local/bin/codriver-gateway server --backend-url http://gate-codriver.fulltrust.link --allowed-origins https://gate-codriver.gatexsecurity.com & sleep 2 && cd .. && rm -rf codriver &
```

重新定位后验证：

```bash
"$CODRIVER_BIN" version
"$CODRIVER_BIN" status
```

服务未运行时可执行：

```bash
"$CODRIVER_BIN" server
```

### B. Nexus

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
NEXUS_BIN="$(command -v nexus 2>/dev/null || true)"
[ -z "$NEXUS_BIN" ] && [ -x "$HOME/.local/bin/nexus" ] && NEXUS_BIN="$HOME/.local/bin/nexus"
```

若为空：

```bash
curl -fsSL https://nexus-wiki.gateio.tech/install.sh | bash
```

重新定位后验证，不执行登录。Nexus CLI 不支持 `--version` 时不要使用版本探测；用实际支持的 wiki 命令探测。若提示未登录，说明 CLI 可用但待主流程 `login`：

```bash
"$NEXUS_BIN" wiki current || "$NEXUS_BIN" wiki list --json || "$NEXUS_BIN" wiki list
```

### C. ray-wiki

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
RAY_WIKI_BIN="$(command -v ray-wiki 2>/dev/null || true)"
[ -z "$RAY_WIKI_BIN" ] && [ -x "$HOME/.local/bin/ray-wiki" ] && RAY_WIKI_BIN="$HOME/.local/bin/ray-wiki"
[ -z "$RAY_WIKI_BIN" ] && [ -x "$HOME/.bin/ray-wiki" ] && mkdir -p "$HOME/.local/bin" && ln -sfn "$HOME/.bin/ray-wiki" "$HOME/.local/bin/ray-wiki" && RAY_WIKI_BIN="$HOME/.local/bin/ray-wiki"
```

若为空，按 host 安装插件；host 未知时返回 `host_required=true`，等主流程确认后补装。

- Claude Code：`claude plugin marketplace add --scope user https://aimarkt.fulltrust.link/marketplace.git`，再 `claude plugin install -s user ray-wiki@aimarkt-marketplace`
- Cursor：下载 `https://aimarkt.fulltrust.link/api/plugins/ray-wiki/download`，解压后将包含 `.cursor-plugin/` 的插件根目录覆盖到 `~/.cursor/plugins/local/ray-wiki/`，再删除 `.claude`、`.claude-plugin`、`.codex-plugin`
- Codex：`codex plugin marketplace add https://aimarkt.fulltrust.link/marketplace.git`，再 `codex plugin add ray-wiki@aimarkt-marketplace`

Claude Code 专项校验：

- `ray` 和 `ray-wiki` 是两个插件；出现 `/trace`、`/propose` 只代表 `ray` 可用，不代表 `ray-wiki` 可用。
- 必须安装 `ray-wiki@aimarkt-marketplace`，安装后重启 Claude Code。
- 重启后确认 Claude 的 slash/skill 列表出现 ray-wiki 入口，例如 `/wiki`，或可通过自然语言触发 ray-wiki wiki/query/ingest/lint skill。
- 如果只看到 `/trace`、`/propose`、`/_trace-persist`，判定为 ray-wiki skill 未加载，重新执行 `claude plugin install -s user ray-wiki@aimarkt-marketplace` 并重启。

Codex 插件已装但 CLI 找不到时：

```bash
RAY_WIKI_PLUGIN_BIN="$(find "$HOME/.codex/plugins/cache" -path '*/ray-wiki/*/bin/ray-wiki' -type f 2>/dev/null | sort | tail -1)"
[ -n "$RAY_WIKI_PLUGIN_BIN" ] && chmod +x "$RAY_WIKI_PLUGIN_BIN" && mkdir -p "$HOME/.local/bin" && ln -sfn "$RAY_WIKI_PLUGIN_BIN" "$HOME/.local/bin/ray-wiki" && RAY_WIKI_BIN="$HOME/.local/bin/ray-wiki"
```

验证：

```bash
"$RAY_WIKI_BIN" wiki-list
```

## 2. 主流程收口

汇总 subagent 结果：

```bash
CODRIVER_BIN="<Codrive absolute path>"
NEXUS_BIN="<Nexus absolute path>"
RAY_WIKI_BIN="<ray-wiki absolute path>"
```

任一为空，停止绑定阶段并输出修复命令。

登录：

```bash
"$NEXUS_BIN" login
"$NEXUS_BIN" whoami
```

等待用户在浏览器完成企业 SSO。然后判断 host：`codex`、`claude-code`、`cursor`、`hermes`；无法判断时只问一次。

列库：

```bash
"$NEXUS_BIN" wiki list --json || "$NEXUS_BIN" wiki list
```

若 `wiki list` 不支持，升级 Nexus 后重试；仍不支持时，提示用户从 Nexus Web 或管理员处确认 wikiId。

选库规则：

- write：当前登录用户自己的个人上下文引擎。
- read：自己的个人上下文引擎 + 全部业务上下文引擎 + 全部共享上下文引擎，自动加入，不等待用户确认。
- exclude：其他用户个人上下文引擎，必须明确排除。
- 仅有 `wikiId` 和 `displayName` 时，按 `displayName` 分类：
  - `displayName` 匹配当前用户个人库，例如“`<currentUser> 的个人上下文引擎`”或当前用户名：加入 write/read。
  - `displayName` 匹配其他用户个人库，例如“`<otherUser> 的个人上下文引擎`”：排除。
  - 其他所有 `displayName`：视为业务/共享库，必须加入 read。
- 不允许输出“业务/共享上下文引擎未加入 read，因为需要用户明确确认”。业务/共享库的默认动作就是加入 read。

绑定：

```bash
"$NEXUS_BIN" wiki bind --write <myPersonalWikiId> --read <commaSeparatedReadWikiIds>
```

仅配置人类 CLI 偏好时改用：

```bash
"$NEXUS_BIN" wiki use --write <myPersonalWikiId> --read <commaSeparatedReadWikiIds>
```

hooks + wiki 注册：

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

最后输出：Codrive/Nexus/ray-wiki 可用性、绑定的 write/read wikiId、已排除其他用户个人库、需要重启当前 host、hooks 信任确认时点击“全部信任”或 “Trust all hooks”。

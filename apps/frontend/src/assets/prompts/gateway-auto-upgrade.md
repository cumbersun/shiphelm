# ShipHelm + Nexus + ray-wiki 更新升级

更新 ShipHelm 本地代理、Nexus 上下文引擎客户端和 ray-wiki。升级/定位阶段并行；登录态复查、选库绑定、hooks、doctor 串行。

## 规则

- 不打印 token、cookie、密钥、登录态、完整 Authorization header。
- 失败不回滚；输出失败原因、已完成项、下一步修复命令。
- 不假设 PATH：Codrive 用 `"$CODRIVER_BIN"`，Nexus 用 `"$NEXUS_BIN"`，ray-wiki 用 `"$RAY_WIKI_BIN"`。
- subagent 只做升级、定位、验证；不得执行 `login`、`wiki bind/use`、hooks install、wiki-register、doctor，不选择 wikiId。
- 保留已有配置；只有升级命令自身需要卸载旧版本时才执行卸载。
- 业务上下文引擎、共享上下文引擎必须自动加入 read；只有明确识别为其他用户个人库的 wiki 才排除。

## 1. 并行升级

同时启动 3 个 subagent。每个 subagent 返回：`bin=<absolute_path>`、`ok=<true|false>`、`summary=<before/after/error>`。

### A. Codrive

定位：

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
CODRIVER_BIN="$(command -v codriver-gateway 2>/dev/null || true)"
[ -z "$CODRIVER_BIN" ] && [ -x "$HOME/.local/bin/codriver-gateway" ] && CODRIVER_BIN="$HOME/.local/bin/codriver-gateway"
[ -n "$CODRIVER_BIN" ] && "$CODRIVER_BIN" version || true
```

执行升级命令（使用当前部署环境提供的安装包地址、后端地址与允许来源）：

```bash
# 请替换为当前 ShipHelm 实例提供的 Gateway 安装包地址与后端地址
curl -fsSL "<SHIPHELM_GATEWAY_DOWNLOAD_URL>" -o gateway.zip && unzip -o gateway.zip -d shiphelm-gateway && cd shiphelm-gateway && ./codriver-gateway service install --no-service --backend-url "<SHIPHELM_BACKEND_URL>" --allowed-origins "<SHIPHELM_WEB_ORIGIN>" && ~/.local/bin/codriver-gateway server --backend-url "<SHIPHELM_BACKEND_URL>" --allowed-origins "<SHIPHELM_WEB_ORIGIN>" & sleep 2 && cd .. && rm -rf shiphelm-gateway &
```

重新定位并验证：

```bash
CODRIVER_BIN="$(command -v codriver-gateway 2>/dev/null || true)"
[ -z "$CODRIVER_BIN" ] && [ -x "$HOME/.local/bin/codriver-gateway" ] && CODRIVER_BIN="$HOME/.local/bin/codriver-gateway"
"$CODRIVER_BIN" version
"$CODRIVER_BIN" status
```

### B. Nexus

定位：

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
NEXUS_BIN="$(command -v nexus 2>/dev/null || true)"
[ -z "$NEXUS_BIN" ] && [ -x "$HOME/.local/bin/nexus" ] && NEXUS_BIN="$HOME/.local/bin/nexus"
```

升级（使用部署方配置的 Nexus 安装脚本地址）：

```bash
curl -fsSL "<NEXUS_INSTALL_SCRIPT_URL>" | bash
```

重新定位并验证。Nexus 不支持 `--version` 时不要使用版本探测；未登录只代表待主流程登录：

```bash
NEXUS_BIN="$(command -v nexus 2>/dev/null || true)"
[ -z "$NEXUS_BIN" ] && [ -x "$HOME/.local/bin/nexus" ] && NEXUS_BIN="$HOME/.local/bin/nexus"
"$NEXUS_BIN" wiki current || "$NEXUS_BIN" wiki list --json || "$NEXUS_BIN" wiki list
```

### C. ray-wiki

定位：

```bash
export PATH="$HOME/.local/bin:$HOME/.bin:$PATH"
RAY_WIKI_BIN="$(command -v ray-wiki 2>/dev/null || true)"
[ -z "$RAY_WIKI_BIN" ] && [ -x "$HOME/.local/bin/ray-wiki" ] && RAY_WIKI_BIN="$HOME/.local/bin/ray-wiki"
```

按 host 升级/重装插件（使用部署方配置的插件市场或安装地址）：

- Claude Code：`/plugin marketplace add "<PLUGIN_MARKETPLACE_URL>"`，再 `/plugin install ray-wiki@<marketplace-name>`
- Cursor：按部署方提供的 ray-wiki 插件安装引导完成更新
- Codex：`codex plugin marketplace add "<PLUGIN_MARKETPLACE_URL>"`，再到 `/plugins` 安装或更新 `ray-wiki`

Claude Code 专项校验：

- `ray` 和 `ray-wiki` 是两个插件；出现 `/trace`、`/propose` 只代表 `ray` 可用，不代表 `ray-wiki` 可用。
- 必须安装或更新 `ray-wiki@<marketplace-name>`，安装后重启 Claude Code。
- 重启后确认 Claude 的 slash/skill 列表出现 ray-wiki 入口，例如 `/wiki`，或可通过自然语言触发 ray-wiki wiki/query/ingest/lint skill。
- 如果只看到 `/trace`、`/propose`、`/_trace-persist`，判定为 ray-wiki skill 未加载，重新执行 `/plugin install ray-wiki@<marketplace-name>` 并重启。

Codex CLI 桥接：

```bash
RAY_WIKI_PLUGIN_BIN="$(find "$HOME/.codex/plugins/cache" -path '*/ray-wiki/*/bin/ray-wiki' -type f 2>/dev/null | sort | tail -1)"
[ -n "$RAY_WIKI_PLUGIN_BIN" ] && chmod +x "$RAY_WIKI_PLUGIN_BIN" && mkdir -p "$HOME/.local/bin" && ln -sfn "$RAY_WIKI_PLUGIN_BIN" "$HOME/.local/bin/ray-wiki" && RAY_WIKI_BIN="$HOME/.local/bin/ray-wiki"
"$RAY_WIKI_BIN" wiki-list
```

## 2. 主流程复查

汇总：

```bash
CODRIVER_BIN="<Codrive absolute path>"
NEXUS_BIN="<Nexus absolute path>"
RAY_WIKI_BIN="<ray-wiki absolute path>"
```

任一为空，停止绑定复查并输出修复命令。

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

重新绑定：

```bash
"$NEXUS_BIN" wiki bind --write <myPersonalWikiId> --read <commaSeparatedReadWikiIds>
```

重装 hooks 并补注册 wiki：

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

最后输出：升级前后可用性、绑定的 write/read wikiId、已排除其他用户个人库、需要重启当前 host、hooks 信任确认时点击“全部信任”或 “Trust all hooks”。

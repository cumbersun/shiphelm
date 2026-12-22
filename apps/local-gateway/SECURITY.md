# codriver-gateway 安全说明

> 本文档说明 `codriver-gateway` 会调用哪些系统命令、为什么需要，以及采取的安全措施。

## 一、系统命令调用说明

### 1. 应用安装检测

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `os.UserHomeDir()` | 获取用户主目录 | 检测 Cursor/Claude/Codex GUI 是否安装 |
| `os.Stat()` | 检查 .app 目录是否存在 | macOS 上检查应用程序是否存在 |
| `exec.Command("open", ...)` | 打开 URL / 自定义协议 | 降级验证：通过 deeplink 检测应用是否可用 |
| `exec.Command("xdg-settings", ...)` | 查询默认 URL 处理器 | Linux 上检测 GUI 应用是否安装 |
| `exec.LookPath()` | 在 PATH 中查找命令 | 检测 CLI（claude/codex）是否可用 |

**不使用** `bash -c "echo $HOME"` 来获取用户目录，统一使用 Go 标准库 `os.UserHomeDir()`。

### 2. 终端启动

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `osascript -e` | macOS 打开 Terminal.app | 用户通过前端启动 CLI 任务时 |
| `gnome-terminal / konsole / xterm` | Linux 打开终端窗口 | 用户通过前端启动 CLI 任务时 |
| `cmd /c start` | Windows 打开命令提示符 | 用户通过前端启动 CLI 任务时 |

Claude 包装脚本结构（无 heredoc、无 cat）：
```bash
#!/bin/bash
cd /working/dir
claude < "/tmp/aicp-prompt-xxx.txt"
rm -f '/tmp/aicp-prompt-xxx.txt' '/tmp/aicp-launch-xxx.sh'
```

Codex 包装脚本结构（使用 bash 内置语法，不产生 cat 子进程）：
```bash
#!/bin/bash
cd /working/dir
_codex_prompt=$(< '/tmp/aicp-prompt-xxx.txt')
script -q /dev/null codex --dangerously-bypass-approvals-and-sandbox "$_codex_prompt"
rm -f '/tmp/aicp-prompt-xxx.txt' '/tmp/aicp-launch-xxx.sh'
exec zsh -i
```

Prompt 内容写入独立的临时文件（只读权限 `0400`），Claude 通过 `< file` 重定向读取，Codex 使用 bash 内置 `$(< file)` 语法读取，**均不使用 heredoc `cat` 模式**。

### 3. 进程管理

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `pgrep -x` | 精确匹配进程名 | 检测 GUI 进程是否需要重启 |
| `pkill -x` | 精确匹配并终止进程 | 重启 GUI 以应用新 MCP 配置 |

使用 `-x` 精确匹配（非 `-f` 模糊匹配），避免误杀其他进程。

### 4. 系统服务

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `launchctl load/unload` | macOS 注册/卸载 launchd 服务 | 安装/卸载系统服务时 |
| `systemctl enable/disable/start/stop` | Linux 管理 systemd 服务 | 安装/卸载系统服务时 |

服务配置文件（plist / unit）**由 Go 程序通过 `os.WriteFile` 生成**，不在 shell 脚本中使用 `cat > << EOF`。

## 二、安装脚本范围

`install.sh` 仅负责：
1. 通过 `curl` 从可信 S3 存储下载二进制到 `~/.local/bin/`
2. 赋予执行权限（`chmod +x`）
3. 调用 `codriver-gateway service install` 完成后续配置

所有配置写入、服务注册、Skill 安装等敏感操作均由 Go 程序执行。

## 三、安全措施

### 3.1 命令白名单

所有 `exec.Command` 调用均在代码中静态声明，不接受运行时动态输入。

### 3.2 参数校验

- 工作目录使用 `os.Getwd()` 降级，不接受用户传入任意路径
- Prompt 内容写入临时文件时使用 `0400` 权限（只读）
- 包装脚本使用 `0700` 权限（仅所有者可执行）

### 3.3 超时控制

- 所有 HTTP 客户端请求均设置了超时时间
- CLI 任务通过 `exec.CommandContext` 支持上下文取消

### 3.4 审计日志

- 服务启动时记录配置来源（配置文件 / 环境变量 / 命令行参数）
- 日志存储在 `~/.gate-codriver/logs/` 目录下

## 四、代码签名状态

当前版本（截至 2026-05-31）：
- **未进行 macOS Developer ID 代码签名**
- 计划在未来版本中添加代码签名，以消除 Gatekeeper 拦截和部分安全工具的启发式检测

## 五、误报处理

如果安全运营中心（SOC）检测到来自 `codriver-gateway` 的告警：

1. 确认二进制路径是否为 `~/.local/bin/codriver-gateway`
2. 确认行为是否匹配本文档描述的正常操作
3. 如确认为误报，请联系安全运营团队添加白名单

**安全运营联系方式**：请参考内部安全文档或飞书群「安全运营中心」。

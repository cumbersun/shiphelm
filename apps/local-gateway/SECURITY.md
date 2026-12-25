# shiphelm-gateway 安全说明

> 本文档说明 `shiphelm-gateway` 会调用哪些系统命令、为什么需要，以及采取的安全措施。

## 一、系统命令调用说明

### 1. 应用安装检测

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `os.UserHomeDir()` | 获取用户主目录 | 检测本机 AI 编码工具是否安装 |
| `exec.Command("xdg-settings", ...)` | 查询默认 URL 处理器 | Linux 上检测 GUI 应用是否安装 |
| `exec.LookPath()` | 在 PATH 中查找命令 | 检测 CLI（claude/codex）是否可用 |

**不使用** `bash -c "echo $HOME"` 来获取用户目录，统一使用 Go 标准库 `os.UserHomeDir()`。

### 2. 终端启动

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `gnome-terminal / konsole / xterm` | Linux 打开终端窗口 | 用户通过前端启动 CLI 任务时 |
| `cmd /c start` | Windows 打开命令提示符 | 用户通过前端启动 CLI 任务时 |

Prompt 内容写入独立的临时文件（只读权限 `0400`），启动后在成功、失败与取消路径均负责清理，**不使用 heredoc `cat` 模式**。

### 3. 进程管理

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `pgrep -x` | 精确匹配进程名 | 检测 GUI 进程是否需要重启 |
| `pkill -x` | 精确匹配并终止进程 | 重启 GUI 以应用新 MCP 配置 |

使用 `-x` 精确匹配（非 `-f` 模糊匹配），避免误杀其他进程。

### 4. 系统服务

| 命令 | 用途 | 触发时机 |
|------|------|---------|
| `systemctl enable/disable/start/stop` | Linux 管理 systemd 服务 | 安装/卸载系统服务时 |

服务配置文件（unit）**由 Go 程序通过 `os.WriteFile` 生成**，不在 shell 脚本中使用 `cat > << EOF`。

## 二、安装脚本范围

`scripts/install.sh` 仅负责：
1. 校验安装包内 `shiphelm-gateway` 可执行文件与监听端口占用
2. 停止已有 Gateway 实例并保留配置与凭据备份
3. 调用 `shiphelm-gateway service install` 完成配置落盘并启动服务

所有配置写入、凭据存储、Skill 安装等敏感操作均由 Go 程序执行。

## 三、安全措施

### 3.1 命令白名单

所有 `exec.Command` 调用均在代码中静态声明，不接受运行时动态输入拼接进 shell。

### 3.2 参数校验与文件权限

- 工作目录使用 `os.Getwd()` 降级，不接受用户传入任意路径
- Prompt 内容写入临时文件时使用 `0400` 权限（只读）
- 包装脚本使用 `0700` 权限（仅所有者可执行）
- 设备凭据使用平台受保护存储（Linux Secret Service 优先，不可用时回退 `0700`/`0600` 受保护文件；Windows DPAPI）

### 3.3 超时控制

- 所有 HTTP 客户端请求均设置了超时时间
- CLI 任务通过 `exec.CommandContext` 支持上下文取消

### 3.4 审计日志

- 服务启动时记录配置来源（配置文件 / 环境变量 / 命令行参数），严禁打印任何票据/令牌/密钥
- 日志存储在 `~/.shiphelm-gateway/logs/` 目录下

## 四、校验与排查

从源码构建的发布包可通过 `SHA256SUMS` 校验完整性（详见 [README.md](README.md)）：

1. 确认二进制路径为 `~/.local/bin/shiphelm-gateway`（或你自定义的安装路径）
2. 校验二进制的 SHA-256 与构建产出的 `SHA256SUMS` 一致
3. 确认监听地址严格绑定在 `127.0.0.1` loopback

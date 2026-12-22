import type { GatewayConfigData } from '@/api/gatewayApi';

/** Only the public installation configuration is accepted; account binding stays in Codrive. */
export function gatewayInstallPrompt(config: GatewayConfigData, updating = false, legacyIdle = false): string {
    if (!config.install_command?.trim()) return '';
    const command = legacyIdle ? `export CODRIVER_ALLOW_LEGACY_STOP=true; ${config.install_command}` : config.install_command;
    return `请帮我在当前电脑${updating ? '更新' : '安装或更新'} Gate Codrive Gateway。

1. 先确认你能在这台电脑执行本地命令，不要在云端、远程主机或容器中安装。检查系统与下面命令是否兼容；不兼容请停止并说明原因，不要自行改写命令或更换安装来源。
2. 检查已有 Gateway 和运行中任务。存在运行中任务时请停止本次操作，让我先结束任务；不要强制停止或绕过任务检查。保留已有账号连接、配置和 CLI 配置，不要先卸载。
3. 检查并使用下面由当前平台提供的完整安装命令。需要执行授权时，说明用途并让我在客户端中授权。不要额外安装 CLI，也不要获取、输出或传递账号绑定凭据。

<platform-install-command>
${command}
</platform-install-command>

4. 安装后确认服务已启动并可连接。失败时说明具体失败步骤与可操作的解决办法，不要仅凭命令已启动就宣称成功。
5. 告诉我实际检查结果，并提醒我返回 Codrive 检查连接。账号连接和 CLI 安装、登录在 Codrive 页面按引导完成。`;
}

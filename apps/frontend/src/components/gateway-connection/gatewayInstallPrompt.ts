import type { GatewayConfigData } from '@/api/gatewayApi';
import {
    buildGatewayInstallGuide,
    type GatewayTargetPlatform,
} from './gatewayPlatformCommands';

/** Only the public installation configuration is accepted; account binding stays in ShipHelm. */
export function gatewayInstallPrompt(
    config: GatewayConfigData,
    updating = false,
    legacyIdle = false,
    platform: GatewayTargetPlatform = 'linux',
): string {
    const rawCommand = config.install_command?.trim() ?? '';
    if (!rawCommand && platform === 'linux') return '';
    const guide = buildGatewayInstallGuide(platform, rawCommand || undefined);
    const command = platform === 'linux' && legacyIdle && rawCommand
        ? `export CODRIVER_ALLOW_LEGACY_STOP=true; ${rawCommand}`
        : platform === 'linux' && rawCommand
            ? rawCommand
            : guide.installCommand;
    return `请帮我在当前电脑${updating ? '更新' : '安装或更新'} ShipHelm Gateway（${guide.title}）。

1. 先确认你能在这台电脑执行本地命令，不要在云端、远程主机或容器中安装。检查操作系统与下方命令是否兼容（支持 Linux Bash 与 Windows PowerShell）；不兼容请停止并说明原因，不要自行更换未知安装来源。
2. 检查已有 Gateway 和运行中任务。存在运行中任务时请停止本次操作，让我先结束任务；不要强制停止或绕过任务检查。保留已有账号连接、配置和 CLI 配置，不要先卸载。
3. 检查并使用下方由当前平台提供的公开安装命令。需要执行授权时，说明用途并让我在客户端中授权。不要额外安装 CLI，也不要获取、输出或传递账号绑定凭据。

<platform-install-command>
${command}
</platform-install-command>

4. 安装后确认 shiphelm-gateway 服务已启动并可连接。失败时说明具体失败步骤与可操作的解决办法，不要仅凭命令已启动就宣称成功。
5. 告诉我实际检查结果，并提醒我返回 ShipHelm 检查连接。账号连接和 CLI 安装、登录在 ShipHelm 页面按引导完成。`;
}

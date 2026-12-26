import type { GatewayBindingCommandData } from '@/api/gatewayApi';

export type GatewayTargetPlatform = 'linux' | 'windows';

export const GATEWAY_PLATFORMS: { id: GatewayTargetPlatform; label: string; shell: string }[] = [
    { id: 'linux', label: 'Linux (Bash)', shell: 'Bash' },
    { id: 'windows', label: 'Windows (PowerShell)', shell: 'PowerShell' },
];

export const GATEWAY_BINARY_LINUX = 'shiphelm-gateway';
export const GATEWAY_BINARY_WINDOWS = 'shiphelm-gateway.exe';

export function gatewayBinaryName(platform: GatewayTargetPlatform): string {
    return platform === 'windows' ? GATEWAY_BINARY_WINDOWS : GATEWAY_BINARY_LINUX;
}

export function bashSingleQuote(value: string): string {
    return `'${value.replace(/'/g, `'\\''`)}'`;
}

export function powershellSingleQuote(value: string): string {
    return `'${value.replace(/'/g, `''`)}'`;
}

export function quoteForPlatform(value: string, platform: GatewayTargetPlatform): string {
    return platform === 'windows' ? powershellSingleQuote(value) : bashSingleQuote(value);
}

/**
 * 将后端下发命令中的旧二进制名（codriver-gateway / ~/.local/bin/codriver-gateway）
 * 统一替换为当前平台对应的 shiphelm-gateway 命令名。
 */
export function normalizeGatewayExecutable(command: string, platform: GatewayTargetPlatform): string {
    const trimmed = command.trim();
    if (!trimmed) return '';
    const binary = gatewayBinaryName(platform);
    return trimmed
        .replace(/(?:~\/\.local\/bin\/|\/usr\/local\/bin\/)?codriver-gateway(?:\.exe)?/g, binary)
        .replace(/^shiphelm-gateway(?:\.exe)?(?=\s|$)/, binary);
}

/**
 * 生成跨平台的一次性票据绑定命令。
 * 优先使用后端返回的 install_token + backend_url 结构化字段按平台安全转义拼接；
 * 仅在缺少结构化字段时回退到对 bind_command 的二进制名归一化。
 */
export function buildGatewayBindCommand(
    data: Pick<GatewayBindingCommandData, 'bind_command' | 'install_token' | 'backend_url'>,
    platform: GatewayTargetPlatform,
): string {
    const token = data.install_token?.trim();
    const backendUrl = data.backend_url?.trim().replace(/\/+$/, '');
    if (token && backendUrl) {
        const binary = gatewayBinaryName(platform);
        const quotedUrl = quoteForPlatform(backendUrl, platform);
        const quotedToken = quoteForPlatform(token, platform);
        return `${binary} service bind --backend-url ${quotedUrl} --bind-token ${quotedToken}`;
    }
    return normalizeGatewayExecutable(data.bind_command ?? '', platform);
}

export type GatewayServiceAction = 'status' | 'start' | 'stop' | 'restart';

export function buildGatewayServiceCommand(
    action: GatewayServiceAction,
    platform: GatewayTargetPlatform,
): string {
    return `${gatewayBinaryName(platform)} ${action}`;
}

export interface GatewayInstallGuide {
    platform: GatewayTargetPlatform;
    title: string;
    downloadHint: string;
    installCommand: string;
    verifyCommand: string;
}

/**
 * 生成 Linux (Bash) 与 Windows (PowerShell) 的公开下载与安装指引，
 * 不假设 macOS 或企业内部下载地址。
 */
export function buildGatewayInstallGuide(
    platform: GatewayTargetPlatform,
    configuredInstallCommand?: string | null,
): GatewayInstallGuide {
    const trimmedConfigured = configuredInstallCommand?.trim() ?? '';
    if (platform === 'windows') {
        return {
            platform: 'windows',
            title: 'Windows (PowerShell)',
            downloadHint: '从 ShipHelm GitHub Releases 下载 Windows 压缩包并解压到 PATH 目录，或在 PowerShell 中验证二进制可用：',
            installCommand: [
                '$dir = "$env:LOCALAPPDATA\\ShipHelm\\bin"',
                'New-Item -ItemType Directory -Force -Path $dir | Out-Null',
                '# 将下载的 shiphelm-gateway.exe 放入 $dir 并加入用户 PATH 后执行：',
                '& "$dir\\shiphelm-gateway.exe" --version',
            ].join('\n'),
            verifyCommand: 'shiphelm-gateway.exe status',
        };
    }

    const linuxInstallCommand = trimmedConfigured
        ? normalizeGatewayExecutable(trimmedConfigured, 'linux')
        : [
            'mkdir -p "$HOME/.local/bin"',
            '# 将从 ShipHelm GitHub Releases 下载的 shiphelm-gateway 放入 ~/.local/bin 后执行：',
            'chmod +x "$HOME/.local/bin/shiphelm-gateway"',
            '"$HOME/.local/bin/shiphelm-gateway" --version',
        ].join('\n');

    return {
        platform: 'linux',
        title: 'Linux (Bash)',
        downloadHint: trimmedConfigured
            ? '在 Linux 终端（Bash）执行当前平台提供的公开安装命令：'
            : '从 ShipHelm GitHub Releases 下载对应架构的 Linux 二进制包，放入 ~/.local/bin 并赋予可执行权限：',
        installCommand: linuxInstallCommand,
        verifyCommand: 'shiphelm-gateway status',
    };
}

export function formatGatewayDevicePlatform(platform?: string, arch?: string): string {
    const rawPlatform = (platform ?? '').trim().toLowerCase();
    const label = rawPlatform === 'windows'
        ? 'Windows'
        : rawPlatform === 'linux'
            ? 'Linux'
            : rawPlatform === 'darwin'
                ? 'macOS'
                : rawPlatform || '未知系统';
    const cleanArch = (arch ?? '').trim();
    return cleanArch ? `${label} (${cleanArch})` : label;
}

export function detectDefaultGatewayPlatform(userAgent?: string): GatewayTargetPlatform {
    const ua = userAgent ?? (typeof navigator !== 'undefined' ? navigator.userAgent : '');
    return /windows/i.test(ua) ? 'windows' : 'linux';
}

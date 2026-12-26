import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';

/**
 * ShipHelm MCP 客户端接入模板（stdio `shiphelm-mcp-server`）。
 *
 * 两条硬规则：
 * 1. 默认仅放 <SHIPHELM_MCP_TOKEN> 占位符，真实明文 Token 只在一次性弹窗的内存中替换；
 * 2. 不生成含明文 Token 的 shell 命令，避免 Token 落入 shell history。
 */
export const SECRET_PLACEHOLDER = '<SHIPHELM_MCP_TOKEN>';
export const MCP_SERVER_NAME = 'shiphelm';
export const MCP_SERVER_COMMAND = 'shiphelm-mcp-server';
export const DEFAULT_MCP_BACKEND_URL = 'http://127.0.0.1:9580';

export type McpClientId =
    | 'cursor'
    | 'claude-code'
    | 'codex'
    | 'vscode'
    | 'gemini-cli'
    | 'other';

export interface McpClientConfigField {
    label: string;
    value: string;
}

export interface McpClientPreset {
    id: McpClientId;
    label: string;
    configLocation: string;
    template?: (backendUrl: string, token: string) => string;
    /** 「其他」按字段拆分展示 */
    fields?: (backendUrl: string, token: string) => McpClientConfigField[];
    steps: string[];
    helpUrl?: string;
}

function jsonTemplate(body: Record<string, unknown>): string {
    return JSON.stringify(body, null, 2);
}

function tomlEscape(value: string): string {
    return value.replace(/\\/g, '\\\\').replace(/"/g, '\\"');
}

function stdioEnv(backendUrl: string, token: string): Record<string, string> {
    return {
        SHIPHELM_MCP_TOKEN: token,
        BACKEND_URL: backendUrl,
    };
}

function mcpServersTemplate(entry: Record<string, unknown>): string {
    return jsonTemplate({ mcpServers: { [MCP_SERVER_NAME]: entry } });
}

export const MCP_CLIENT_PRESETS: McpClientPreset[] = [
    {
        id: 'cursor',
        label: 'Cursor',
        configLocation: '~/.cursor/mcp.json',
        template: (backendUrl, token) => mcpServersTemplate({
            command: MCP_SERVER_COMMAND,
            env: stdioEnv(backendUrl, token),
        }),
        steps: [
            '打开或新建 ~/.cursor/mcp.json',
            '粘贴下方 ShipHelm MCP 配置（确认已安装 shiphelm-mcp-server）',
            '在 Cursor 设置的 MCP 面板中确认 shiphelm 已连接',
        ],
        helpUrl: 'https://cursor.com/docs/mcp',
    },
    {
        id: 'claude-code',
        label: 'Claude Code',
        configLocation: '项目根目录 .mcp.json',
        template: (backendUrl, token) => mcpServersTemplate({
            command: MCP_SERVER_COMMAND,
            env: stdioEnv(backendUrl, token),
        }),
        steps: [
            '在项目根目录创建或更新 .mcp.json',
            '粘贴下方 ShipHelm MCP 配置',
            '重启 Claude Code，执行 /mcp 确认 shiphelm 已连接',
        ],
        helpUrl: 'https://docs.anthropic.com/en/docs/claude-code/mcp',
    },
    {
        id: 'codex',
        label: 'Codex',
        configLocation: '~/.codex/config.toml',
        template: (backendUrl, token) => [
            `[mcp_servers.${MCP_SERVER_NAME}]`,
            `command = "${MCP_SERVER_COMMAND}"`,
            '',
            `[mcp_servers.${MCP_SERVER_NAME}.env]`,
            `SHIPHELM_MCP_TOKEN = "${tomlEscape(token)}"`,
            `BACKEND_URL = "${tomlEscape(backendUrl)}"`,
            '',
        ].join('\n'),
        steps: [
            '打开或新建 ~/.codex/config.toml',
            '将下方配置追加到文件末尾',
            '重启 Codex，输入 /mcp 确认 shiphelm 已连接',
        ],
        helpUrl: 'https://developers.openai.com/codex/mcp',
    },
    {
        id: 'vscode',
        label: 'VS Code',
        configLocation: '工作区 .vscode/mcp.json',
        template: (backendUrl, token) => jsonTemplate({
            servers: {
                [MCP_SERVER_NAME]: {
                    type: 'stdio',
                    command: MCP_SERVER_COMMAND,
                    env: stdioEnv(backendUrl, token),
                },
            },
        }),
        steps: [
            '在工作区创建 .vscode/mcp.json',
            '粘贴下方配置',
            '在 Copilot Chat 的 Agent 模式中确认 shiphelm 工具可用',
        ],
        helpUrl: 'https://code.visualstudio.com/docs/agent-customization/mcp-servers',
    },
    {
        id: 'gemini-cli',
        label: 'Gemini CLI',
        configLocation: '~/.gemini/settings.json',
        template: (backendUrl, token) => mcpServersTemplate({
            command: MCP_SERVER_COMMAND,
            env: stdioEnv(backendUrl, token),
        }),
        steps: [
            '打开或新建 ~/.gemini/settings.json',
            '将 shiphelm 加入 mcpServers',
            '重启 Gemini CLI，执行 /mcp 确认已连接',
        ],
        helpUrl: 'https://github.com/google-gemini/gemini-cli/blob/main/docs/tools/mcp-server.md',
    },
    {
        id: 'other',
        label: '其他',
        configLocation: '任意支持 stdio MCP Server 的客户端',
        fields: (backendUrl, token) => [
            { label: 'Transport', value: 'stdio' },
            { label: 'Command', value: MCP_SERVER_COMMAND },
            { label: 'SHIPHELM_MCP_TOKEN', value: token },
            { label: 'BACKEND_URL', value: backendUrl },
        ],
        steps: [
            '在客户端中新增一个 stdio 类型的 MCP Server',
            '填入下方命令与环境变量即可连接 ShipHelm',
        ],
    },
];

export const DEFAULT_MCP_CLIENT_ID: McpClientId = 'cursor';

export function findClientPreset(id: string | null | undefined): McpClientPreset {
    return MCP_CLIENT_PRESETS.find((preset) => preset.id === id)
        ?? MCP_CLIENT_PRESETS.find((preset) => preset.id === DEFAULT_MCP_CLIENT_ID)!;
}

/**
 * 解析 ShipHelm MCP Server 的 BACKEND_URL：
 * 优先使用显式传入的 backendUrl；否则若后端返回了有效 HTTP(S) endpoint 则提取其 origin（去除 /agent-mcp* 路径）；
 * 最终回退到默认本机 Inner 地址 http://127.0.0.1:9580。
 */
export function resolveClientBackendUrl(
    connection?: AgentMcpConnection | null,
    overrideBackendUrl?: string | null,
): string {
    const candidate = overrideBackendUrl?.trim() || connection?.endpoint?.trim();
    if (!candidate) return DEFAULT_MCP_BACKEND_URL;
    try {
        const parsed = new URL(candidate);
        if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
            return DEFAULT_MCP_BACKEND_URL;
        }
        if (parsed.pathname.startsWith('/agent-mcp')) {
            return parsed.origin;
        }
        return candidate.replace(/\/+$/, '');
    } catch {
        return DEFAULT_MCP_BACKEND_URL;
    }
}

export function buildClientConfig(
    preset: McpClientPreset,
    connection?: AgentMcpConnection | null,
    secret: string = SECRET_PLACEHOLDER,
    overrideBackendUrl?: string | null,
): string {
    if (!preset.template) return '';
    const backendUrl = resolveClientBackendUrl(connection, overrideBackendUrl);
    return preset.template(backendUrl, secret);
}

export function buildClientFields(
    preset: McpClientPreset,
    connection?: AgentMcpConnection | null,
    secret: string = SECRET_PLACEHOLDER,
    overrideBackendUrl?: string | null,
): McpClientConfigField[] {
    if (!preset.fields) return [];
    const backendUrl = resolveClientBackendUrl(connection, overrideBackendUrl);
    return preset.fields(backendUrl, secret);
}

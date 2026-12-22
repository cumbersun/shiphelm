import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';

/**
 * 各客户端的接入模板。写法全部对照官方文档核对过（见每项的 helpUrl），
 * 其中 Codex / Claude Code / Cursor 三种是本项目线上已在用的形态。
 *
 * 两条硬规则：
 * 1. 模板里只放 <SECRET> 占位，真实 Secret 只在浏览器内存里替换；
 * 2. 不提供带 Secret 的 CLI 命令，避免 Secret 进入 shell history。
 */
export const SECRET_PLACEHOLDER = '<SECRET>';
export const MCP_SERVER_NAME = 'codrive';

export type McpClientId =
    | 'codex'
    | 'claude-code'
    | 'cursor'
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
    /** 推荐但非鉴权必需的 X-MCP-Client-ID */
    clientId?: string;
    configLocation: string;
    /** Cursor 的工具名校验器不接受 codrive.bug.save 里的点号，必须走下划线别名端点 */
    useCursorEndpoint?: boolean;
    template?: (endpoint: string, secret: string, clientId?: string) => string;
    /** 「其他」不拼特定格式，分字段展示 */
    fields?: (endpoint: string, secret: string) => McpClientConfigField[];
    steps: string[];
    helpUrl?: string;
}

function jsonTemplate(body: Record<string, unknown>): string {
    return JSON.stringify(body, null, 2);
}

function headers(secret: string, clientId?: string): Record<string, string> {
    const result: Record<string, string> = { Authorization: `Bearer ${secret}` };
    if (clientId) result['X-MCP-Client-ID'] = clientId;
    return result;
}

function mcpServersTemplate(entry: Record<string, unknown>): string {
    return jsonTemplate({ mcpServers: { [MCP_SERVER_NAME]: entry } });
}

export const MCP_CLIENT_PRESETS: McpClientPreset[] = [
    {
        id: 'codex',
        label: 'Codex',
        clientId: 'codex',
        configLocation: '~/.codex/config.toml',
        template: (endpoint, secret, clientId) => [
            `[mcp_servers.${MCP_SERVER_NAME}]`,
            `url = "${endpoint}"`,
            '',
            `[mcp_servers.${MCP_SERVER_NAME}.http_headers]`,
            `Authorization = "Bearer ${secret}"`,
            `X-MCP-Client-ID = "${clientId ?? 'codex'}"`,
            '',
        ].join('\n'),
        steps: [
            '打开或新建 ~/.codex/config.toml',
            '把下面的配置追加进去',
            '重启 Codex，输入 /mcp 确认 codrive 已连接',
        ],
        helpUrl: 'https://developers.openai.com/codex/mcp',
    },
    {
        id: 'claude-code',
        label: 'Claude Code',
        clientId: 'claude-code',
        configLocation: '项目根目录 .mcp.json',
        template: (endpoint, secret, clientId) => mcpServersTemplate({
            type: 'http',
            url: endpoint,
            headers: headers(secret, clientId),
        }),
        steps: [
            '在项目根目录创建 .mcp.json',
            '粘贴下面的配置',
            '重启 Claude Code，用 /mcp 确认 codrive 已连接',
        ],
        helpUrl: 'https://docs.anthropic.com/en/docs/claude-code/mcp',
    },
    {
        id: 'cursor',
        label: 'Cursor',
        clientId: 'cursor',
        configLocation: '~/.cursor/mcp.json',
        useCursorEndpoint: true,
        template: (endpoint, secret, clientId) => mcpServersTemplate({
            type: 'streamableHttp',
            url: endpoint,
            headers: headers(secret, clientId),
        }),
        steps: [
            '打开或新建 ~/.cursor/mcp.json',
            '粘贴下面的配置（Cursor 使用兼容端点，工具名以下划线形式呈现）',
            '在 Cursor 设置的 MCP 面板里确认 codrive 已连接',
        ],
        helpUrl: 'https://cursor.com/docs/mcp',
    },
    {
        id: 'vscode',
        label: 'VS Code',
        clientId: 'vscode-copilot',
        configLocation: '工作区 .vscode/mcp.json',
        template: (endpoint, secret, clientId) => jsonTemplate({
            servers: {
                [MCP_SERVER_NAME]: {
                    type: 'http',
                    url: endpoint,
                    headers: headers(secret, clientId),
                },
            },
        }),
        steps: [
            '在工作区创建 .vscode/mcp.json',
            '粘贴下面的配置',
            '在 Copilot Chat 的 Agent 模式下确认 codrive 工具可用',
        ],
        helpUrl: 'https://code.visualstudio.com/docs/agent-customization/mcp-servers',
    },
    {
        id: 'gemini-cli',
        label: 'Gemini CLI',
        clientId: 'gemini-cli',
        configLocation: '~/.gemini/settings.json',
        template: (endpoint, secret, clientId) => mcpServersTemplate({
            httpUrl: endpoint,
            headers: headers(secret, clientId),
        }),
        steps: [
            '打开或新建 ~/.gemini/settings.json',
            '把 codrive 加进 mcpServers',
            '重启 Gemini CLI，用 /mcp 确认已连接',
        ],
        helpUrl: 'https://github.com/google-gemini/gemini-cli/blob/main/docs/tools/mcp-server.md',
    },
    {
        id: 'other',
        label: '其他',
        configLocation: '任意兼容 Streamable HTTP 与自定义 Header 的 MCP 客户端',
        fields: (endpoint, secret) => [
            { label: 'Transport', value: 'Streamable HTTP' },
            { label: 'Endpoint', value: endpoint },
            { label: 'Authorization', value: `Bearer ${secret}` },
            { label: 'X-MCP-Client-ID（可选）', value: 'other' },
        ],
        steps: [
            '在客户端里新建一个 Streamable HTTP 类型的 MCP Server',
            '填入下面的 Endpoint 与请求头',
        ],
    },
];

export const DEFAULT_MCP_CLIENT_ID: McpClientId = 'codex';

export function findClientPreset(id: string | null | undefined): McpClientPreset {
    return MCP_CLIENT_PRESETS.find((preset) => preset.id === id)
        ?? MCP_CLIENT_PRESETS.find((preset) => preset.id === DEFAULT_MCP_CLIENT_ID)!;
}

/** Cursor 走兼容端点，其余一律用主端点。 */
export function resolveClientEndpoint(preset: McpClientPreset, connection?: AgentMcpConnection | null): string {
    if (!connection) return '';
    return preset.useCursorEndpoint ? connection.cursor_endpoint || connection.endpoint : connection.endpoint;
}

export function buildClientConfig(
    preset: McpClientPreset,
    connection: AgentMcpConnection | null | undefined,
    secret: string = SECRET_PLACEHOLDER,
): string {
    const endpoint = resolveClientEndpoint(preset, connection);
    if (!endpoint || !preset.template) return '';
    return preset.template(endpoint, secret, preset.clientId);
}

export function buildClientFields(
    preset: McpClientPreset,
    connection: AgentMcpConnection | null | undefined,
    secret: string = SECRET_PLACEHOLDER,
): McpClientConfigField[] {
    const endpoint = resolveClientEndpoint(preset, connection);
    if (!endpoint || !preset.fields) return [];
    return preset.fields(endpoint, secret);
}

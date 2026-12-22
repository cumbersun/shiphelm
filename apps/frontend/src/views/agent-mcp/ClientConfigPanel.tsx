import { analytics, MCP_EVENTS } from '@/lib/analytics';
import { Button, Tabs } from '@gate/gate-ui';
import { IconCopy as Copy } from '@/ui/icons';
import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
import {
    buildClientConfig,
    buildClientFields,
    findClientPreset,
    MCP_CLIENT_PRESETS,
    SECRET_PLACEHOLDER,
    type McpClientId,
} from './clientPresets';
import { copyText } from './copyText';

/**
 * 客户端 Tag + 当前客户端的配置。主页面与一次性 Secret 弹窗共用同一套渲染：
 * 区别只在传入的 secret 是占位符还是刚创建出来的真实值。
 */
export interface ClientConfigPanelProps {
    connection?: AgentMcpConnection | null;
    selected: McpClientId;
    onSelect: (id: McpClientId) => void;
    /** 只在一次性弹窗里传真实 Secret；主页面用占位符。 */
    secret?: string;
}

export function ClientConfigPanel({ connection, selected, onSelect, secret = SECRET_PLACEHOLDER }: ClientConfigPanelProps) {
    const preset = findClientPreset(selected);
    const config = buildClientConfig(preset, connection, secret);
    const fields = buildClientFields(preset, connection, secret);
    const hasEndpoint = Boolean(connection?.endpoint);

    return (
        <section className="flex flex-col gap-3">
            <div className="overflow-x-auto pb-1">
                <Tabs
                    type="tabsCard"
                    size="sm"
                    value={preset.id}
                    removeAnimation
                    onChange={(value) => onSelect(value as McpClientId)}
                >
                    <Tabs.List>
                        {MCP_CLIENT_PRESETS.map((item) => (
                            <Tabs.Tab key={item.id} value={item.id}>{item.label}</Tabs.Tab>
                        ))}
                    </Tabs.List>
                </Tabs>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    配置位置：{preset.configLocation}
                </span>
                {preset.helpUrl ? (
                    <a
                        href={preset.helpUrl}
                        target="_blank"
                        rel="noreferrer noopener"
                        className="text-[12px] text-[var(--color-brand-primary,var(--app-accent))]"
                    >
                        查看官方接入说明 ↗
                    </a>
                ) : null}
            </div>

            {!hasEndpoint ? (
                <div className="rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-3 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    Endpoint 不可用，暂时无法生成配置。
                </div>
            ) : null}

            {hasEndpoint && config ? (
                <div className="flex flex-col gap-2">
                    <pre className="overflow-x-auto rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-4 font-mono text-[12px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                        {config}
                    </pre>
                    <div>
                        <Button
                            type="secondary"
                            size="sm"
                            leftSection={<Copy size={14} stroke={1.5} />}
                            onClick={() => void copyText(config, `已复制 ${preset.label} 配置`).then((ok) => {
                                analytics.track(MCP_EVENTS.CONFIG_COPY, { client: preset.id, result: ok ? 'success' : 'fail' });
                            })}
                        >
                            复制配置
                        </Button>
                    </div>
                </div>
            ) : null}

            {hasEndpoint && fields.length > 0 ? (
                <div className="flex flex-col gap-2">
                    {fields.map((field) => (
                        <div
                            key={field.label}
                            className="flex flex-wrap items-center gap-3 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-2"
                        >
                            <span className="w-[160px] shrink-0 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{field.label}</span>
                            <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[12px] text-[var(--color-text-text-primary,var(--app-text))]">{field.value}</code>
                            <Button type="tertiary" size="sm" leftSection={<Copy size={14} stroke={1.5} />} onClick={() => void copyText(field.value, '已复制')}>
                                复制
                            </Button>
                        </div>
                    ))}
                </div>
            ) : null}

            <ol className="m-0 flex list-decimal flex-col gap-1 pl-5 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                {preset.steps.map((step) => <li key={step}>{step}</li>)}
            </ol>
        </section>
    );
}

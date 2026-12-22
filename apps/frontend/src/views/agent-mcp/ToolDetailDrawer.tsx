import { Button } from '@gate/gate-ui';
import { IconCopy as Copy } from '@/ui/icons';
import { DrawerClose, RightDrawer, Tag } from '@/ui';
import type { AgentMcpToolItem } from '@/api/agentMcpCatalogApi';
import { copyText } from './copyText';

export interface ToolDetailDrawerProps {
    tool: AgentMcpToolItem | null;
    /** URL 指向的工具不存在时提示，而不是静默什么都不显示。 */
    missingToolName?: string;
    onClose: () => void;
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
    return (
        <section className="flex flex-col gap-2">
            <h3 className="m-0 text-[13px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">{title}</h3>
            {children}
        </section>
    );
}

/** 抽屉只读：不执行工具，也不展示原始 JSON Schema。 */
export function ToolDetailDrawer({ tool, missingToolName, onClose }: ToolDetailDrawerProps) {
    const open = Boolean(tool) || Boolean(missingToolName);
    return (
        <RightDrawer open={open} onOpenChange={(next) => { if (!next) onClose(); }} width="min(640px, calc(100vw - 24px))">
            <div className="flex h-full flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                <header className="flex shrink-0 items-center gap-3 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-4">
                    <h2 className="m-0 min-w-0 flex-1 truncate text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">
                        {tool?.title || tool?.name || '工具详情'}
                    </h2>
                    <DrawerClose ariaLabel="关闭工具详情" onClick={onClose} />
                </header>
                <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto p-5">
                    {!tool && missingToolName ? (
                        <p className="m-0 rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            工具 {missingToolName} 不存在或已下线。
                        </p>
                    ) : null}
                    {tool ? (
                        <>
                            <div className="flex flex-col gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                                <div className="flex flex-wrap items-center gap-2">
                                    <Tag variant="status" tone={tool.kind === 'write' ? 'warning' : 'muted'}>
                                        {tool.kind === 'write' ? '写操作' : '只读'}
                                    </Tag>
                                    {tool.requires_confirmation ? <Tag variant="status" tone="warning">需要确认</Tag> : null}
                                </div>
                                <div className="flex items-center gap-2">
                                    <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                        {tool.name}
                                    </code>
                                    <Button type="tertiary" size="sm" leftSection={<Copy size={14} stroke={1.5} />} onClick={() => void copyText(tool.name, '已复制工具名')}>
                                        复制
                                    </Button>
                                </div>
                            </div>

                            {tool.description ? (
                                <Section title="描述">
                                    <p className="m-0 text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{tool.description}</p>
                                </Section>
                            ) : null}

                            {tool.logic ? (
                                <Section title="用途与执行逻辑">
                                    <p className="m-0 whitespace-pre-wrap text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{tool.logic}</p>
                                </Section>
                            ) : null}

                            <Section title={`输入参数（${tool.inputs.length}）`}>
                                {tool.inputs.length === 0 ? (
                                    <p className="m-0 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">该工具不需要参数。</p>
                                ) : (
                                    <div className="flex flex-col">
                                        {tool.inputs.map((input) => (
                                            <div key={input.name} className="flex flex-col gap-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] py-2">
                                                <div className="flex flex-wrap items-center gap-2">
                                                    <code className="font-mono text-[12px] text-[var(--color-text-text-primary,var(--app-text))]">{input.name}</code>
                                                    <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{input.type}</span>
                                                    {input.required ? <Tag variant="status" tone="warning">必填</Tag> : null}
                                                </div>
                                                {input.description ? (
                                                    <p className="m-0 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{input.description}</p>
                                                ) : null}
                                            </div>
                                        ))}
                                    </div>
                                )}
                            </Section>
                        </>
                    ) : null}
                </div>
            </div>
        </RightDrawer>
    );
}

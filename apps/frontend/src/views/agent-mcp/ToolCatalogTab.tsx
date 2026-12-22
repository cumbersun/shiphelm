import { useMemo } from 'react';
import { Alert, Button, Skeleton, Tabs } from '@gate/gate-ui';
import { IconTool as Wrench, IconChevronRight as ChevronRight } from '@/ui/icons';
import { SearchInput, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { AgentMcpToolItem } from '@/api/agentMcpCatalogApi';

export type ToolKindFilter = 'all' | 'read' | 'write';

export interface ToolCatalogTabProps {
    tools: AgentMcpToolItem[];
    loading?: boolean;
    error?: boolean;
    keyword: string;
    kind: ToolKindFilter;
    onKeywordChange: (keyword: string) => void;
    onKindChange: (kind: ToolKindFilter) => void;
    onSelect: (tool: AgentMcpToolItem) => void;
    onRetry?: () => void;
}

const KIND_FILTERS: Array<{ key: ToolKindFilter; label: string }> = [
    { key: 'all', label: '全部' },
    { key: 'read', label: '只读' },
    { key: 'write', label: '写操作' },
];

/** 搜索匹配名称、标题、说明和领域；与权限筛选取交集；顺序沿用服务端，不按相关度重排。 */
export function filterTools(tools: AgentMcpToolItem[], keyword: string, kind: ToolKindFilter): AgentMcpToolItem[] {
    const normalized = keyword.trim().toLowerCase();
    return tools.filter((tool) => {
        if (kind !== 'all' && tool.kind !== kind) return false;
        if (!normalized) return true;
        return [tool.name, tool.title, tool.description, tool.domain ?? '']
            .some((field) => field.toLowerCase().includes(normalized));
    });
}

function ToolListSkeleton() {
    return (
        <div className="flex flex-col">
            {[0, 1, 2, 3, 4].map((row) => (
                <div key={row} className="flex items-center gap-4 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] py-3">
                    <Skeleton h={16} w={240} />
                    <div className="min-w-0 flex-1"><Skeleton h={16} w="100%" /></div>
                    <Skeleton h={16} w={56} />
                </div>
            ))}
        </div>
    );
}

export function ToolCatalogTab(props: ToolCatalogTabProps) {
    const { tools, loading, error, keyword, kind, onKeywordChange, onKindChange, onSelect, onRetry } = props;
    const visible = useMemo(() => filterTools(tools, keyword, kind), [tools, keyword, kind]);

    return (
        <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <SearchInput
                    iconVariant="management-list"
                    styles={{ container: { borderRadius: 99 }, input: { borderRadius: 99 } }}
                    size="xs"
                    h={32}
                    value={keyword}
                    onChange={(event) => onKeywordChange(event.target.value)}
                    placeholder="搜索工具名称或说明"
                    className="w-[280px]"
                />
                <Tabs
                    type="tabsCard"
                    size="sm"
                    value={kind}
                    removeAnimation
                    onChange={(value) => onKindChange(value as ToolKindFilter)}
                >
                    <Tabs.List>
                        {KIND_FILTERS.map((filter) => (
                            <Tabs.Tab key={filter.key} value={filter.key}>{filter.label}</Tabs.Tab>
                        ))}
                    </Tabs.List>
                </Tabs>
            </div>

            {loading ? <ToolListSkeleton /> : error ? (
                <Alert
                    type="error"
                    title="工具目录加载失败"
                    rightSection={onRetry ? <Button type="secondary" size="sm" onClick={onRetry}>重新加载</Button> : undefined}
                >
                    暂时无法获取 MCP 工具，请稍后重试。
                </Alert>
            ) : visible.length === 0 ? (
                <EmptyState label="暂无匹配的工具" />
            ) : (
                <div className="flex flex-col">
                    {visible.map((tool) => (
                        <button
                            key={tool.name}
                            type="button"
                            onClick={() => onSelect(tool)}
                            className="group flex cursor-pointer flex-wrap items-center gap-x-3 gap-y-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-transparent px-3 py-3 text-left transition-colors first:rounded-t-[8px] last:rounded-b-[8px] hover:bg-[var(--color-cmpt-component-hover,var(--app-surface-alt))]"
                        >
                            <div className="flex min-w-[220px] flex-col gap-0.5">
                                <span className="flex items-center gap-2 text-[13px] font-medium text-[var(--color-text-text-primary)]"><Wrench size={16} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden />{tool.title || tool.name}</span>
                                <code className="font-mono text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{tool.name}</code>
                            </div>
                            <span className="min-w-0 flex-1 truncate text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {tool.description}
                            </span>
                            {tool.domain ? <Tag variant="category" tone="slate">{tool.domain}</Tag> : null}
                            <Tag variant="status" tone={tool.kind === 'write' ? 'warning' : 'muted'}>
                                {tool.kind === 'write' ? '写操作' : '只读'}
                            </Tag>
                            <ChevronRight size={14} stroke={1.5} className="text-[var(--color-text-text-tertiary,var(--app-text-muted))] transition-transform group-hover:translate-x-0.5" aria-hidden />
                        </button>
                    ))}
                </div>
            )}
        </div>
    );
}

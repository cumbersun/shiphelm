import { IconLayoutGrid, IconRobotFace, IconStack2 } from '@/ui/icons';
import { managementFilterSelectClassNames } from '@/components/advanced-entity/managementListStyles';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { HubInitialEmpty, HubListHeader, HubListTable, hubColumns } from '@/components/hub/HubList';
import { AGENT_SCENES } from './agentScenes';
import { useMemo, useState } from 'react';
import { Select } from '@gate/gate-ui';
import type { AgentItemDTO, PlatformAgentItemDTO } from '@/api/agentApi';
import { EmptyState } from '@/ui/EmptyState';
import type { TagCategoryTone } from '@/ui/Tag';
import { HubCategoryTag } from '@/components/HubScopeTag';
import './agentHubList.css';

interface ListQuery<T> {
    data?: T[];
    isPending: boolean;
    isError: boolean;
    refetch: () => unknown;
}

interface AgentHubListProps {
    myQuery: ListQuery<AgentItemDTO>;
    platformQuery: ListQuery<PlatformAgentItemDTO>;
    onOpen: (panel: { kind: 'detail' | 'platform'; agentId: string }) => void;
    onCreate: () => void;
    onFavorite: (agent: AgentItemDTO | PlatformAgentItemDTO) => void;
    favoritePendingIds: Set<string>;
}

// These endpoints return server-local dates without an offset. Keep calendar values
// intact instead of treating the legacy strings as UTC and shifting them again.
function agentDate(value?: string) {
    return value ? Date.parse(value.replace(' ', 'T')) || 0 : 0;
}

const sceneTones: Record<string, TagCategoryTone> = {
    竞品分析: 'cyan',
    需求设计: 'green',
    UI设计: 'purple',
    技术方案设计: 'indigo',
    开发: 'amber',
    测试: 'teal',
    产品: 'green',
    其他: 'slate',
};

function renderSceneTag(scene?: string) {
    const label = scene || '其他';
    return <HubCategoryTag tone={sceneTones[label] ?? 'slate'} label={label} />;
}

type AgentRow = (AgentItemDTO | PlatformAgentItemDTO) & { kind: 'detail' | 'platform'; readOnly?: boolean };

export function AgentHubList({ myQuery, platformQuery, onOpen, onCreate, onFavorite, favoritePendingIds }: AgentHubListProps) {
    const [tab, setTab] = useState<'all' | 'mine' | 'favorites'>('all');
    const [search, setSearch] = useState('');
    const [scene, setScene] = useState('all');
    const [scope, setScope] = useState('all');
    const privateRows: AgentRow[] = (myQuery.data ?? []).map((agent) => ({ ...agent, kind: 'detail' as const }));
    const publicRows: AgentRow[] = (platformQuery.data ?? []).map((agent) => ({ ...agent, kind: 'platform' as const, readOnly: false }));
    // A linked private Agent has its own ID and cancel-reference action. Preserve
    // that entry in All so the existing management flow remains reachable.
    const allRows = [...publicRows, ...privateRows];
    const rows = tab === 'mine'
        ? privateRows.filter((agent) => !agent.readOnly && (agent as AgentItemDTO).isOwned !== false)
        : tab === 'favorites' ? allRows.filter((agent) => agent.isFavorited) : allRows;
    const term = search.trim().toLocaleLowerCase();
    // 默认最近更新在前；表头排序在此基础上进行，取消排序恢复默认顺序。
    const visibleRows = rows.filter((agent) =>
        (scene === 'all' || (agent.scene || '其他') === scene)
        && (scope === 'all' || agent.scopeType === scope)
        && `${agent.name} ${agent.description}`.toLocaleLowerCase().includes(term),
    ).sort((a, b) => agentDate(b.updatedAt || b.createdAt) - agentDate(a.updatedAt || a.createdAt) || a.id.localeCompare(b.id));
    const loading = rows.length === 0 && (myQuery.isPending || (tab !== 'mine' && platformQuery.isPending));
    const failed = myQuery.isError || (tab !== 'mine' && platformQuery.isError);
    const initialEmpty = tab !== 'favorites' && !loading && !failed && rows.length === 0 && !term && scene === 'all' && scope === 'all';
    const open = (agent: AgentRow) => onOpen({ kind: agent.kind, agentId: agent.id });

    const columns = useMemo(() => [
        hubColumns.name<AgentRow>({
            getName: (agent) => agent.name,
            icon: <IconRobotFace size={16} stroke={1.5} />,
            getSuffix: (agent) => agent.readOnly ? <span className="agent-hub-reference shrink-0">已添加</span> : null,
        }),
        hubColumns.description<AgentRow>((agent) => agent.description),
        hubColumns.custom<AgentRow>('scene', '使用场景', 112, (agent) => renderSceneTag(agent.scene)),
        hubColumns.scope<AgentRow>((agent) => agent.scopeType ? agent.scopeType !== 'PRIVATE' : undefined),
        hubColumns.custom<AgentRow>('skills', 'Skills', 180, (agent) => (
            <RequirementMultiValueCell label="Skills" tone="neutral" values={[...new Set(agent.skills?.filter(Boolean) ?? [])].map((skill) => ({ id: skill, label: skill }))} />
        ), true),
        hubColumns.owner<AgentRow>((agent) => ({ name: agent.owner, avatarUrl: agent.ownerAvatarUrl })),
        hubColumns.version<AgentRow>((agent) => `v${(agent.version || '0.0.1').replace(/^v/i, '')}`),
        hubColumns.count<AgentRow>('callCount', '调用次数', (agent) => agent.callCount),
        hubColumns.favorite<AgentRow>({
            getCount: (agent) => agent.favoriteCount, isFavorited: (agent) => Boolean(agent.isFavorited), getName: (agent) => agent.name,
            isPending: (agent) => favoritePendingIds.has(agent.id), onToggle: (agent) => onFavorite(agent),
        }),
        hubColumns.updatedAt<AgentRow>((agent) => agent.updatedAt || agent.createdAt),
    ], [favoritePendingIds, onFavorite]);

    return (
        <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden" aria-label="AgentHub" data-node-id="5435:672116">
            <HubListHeader
                tab={tab}
                onTabChange={(value) => setTab(value as typeof tab)}
                createLabel="新建Agent"
                onCreate={onCreate}
                searchValue={search}
                onSearchChange={setSearch}
                searchPlaceholder="搜索Agent"
                filters={<>
                    <Select
                        leftSection={<IconLayoutGrid size={14} stroke={2} aria-hidden />}
                        aria-label="使用场景" size="xs" className="!w-[160px] !shrink-0" classNames={managementFilterSelectClassNames(scene !== 'all')} value={scene} allowDeselect={false}
                        data={[{ value: 'all', label: '所有使用场景' }, ...AGENT_SCENES.map((value) => ({ value, label: value }))]}
                        onChange={(value: string | null) => setScene(value || 'all')}
                    />
                    <Select
                        leftSection={<IconStack2 size={14} stroke={2} aria-hidden />}
                        aria-label="级别" size="xs" className="!w-[160px] !shrink-0" classNames={managementFilterSelectClassNames(scope !== 'all')} value={scope} allowDeselect={false}
                        data={[{ value: 'all', label: '所有级别' }, { value: 'PRIVATE', label: '个人级' }, { value: 'PUBLIC', label: '组织级' }]}
                        onChange={(value: string | null) => setScope(value || 'all')}
                    />
                </>}
            />
            {initialEmpty ? (
                <HubInitialEmpty label="还没有 Agent" actionLabel="立即创建" onAction={onCreate} />
            ) : (
                <HubListTable<AgentRow>
                    rows={visibleRows}
                    columns={columns}
                    getRowId={(agent) => `${agent.kind}:${agent.id}`}
                    loading={loading}
                    error={failed ? '部分 Agent 加载失败' : false}
                    onRetry={() => { void myQuery.refetch(); if (tab === 'all') void platformQuery.refetch(); }}
                    onRowClick={open}
                    empty={<EmptyState />}
                    entityUnit="个 Agent"
                    minTableWidth={1420}
                    resetKey={`${tab}|${term}|${scene}|${scope}`}
                />
            )}
        </section>
    );
}

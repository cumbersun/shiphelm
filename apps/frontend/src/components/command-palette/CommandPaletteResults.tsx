import { ConcentricRing } from '@/ui/ConcentricRing';
import type { ReactNode } from 'react';
import { Skeleton } from '@gate/gate-ui';
import {
    Bug,
    CalendarDays,
    CheckSquare2,
    FolderKanban,
    LayoutDashboard,
    ListFilter,
    Plus,
    Star,
    Workflow,
} from 'lucide-react';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import {
    renderBugSeverityTag,
    renderBugStatusTag,
    renderEntityPriorityTag,
    renderProjectStatusTag,
    renderRequirementQueryViewStatusTag,
    renderTaskStatusTag,
} from '@/components/advanced-entity/entityListTagCells';
import { commandItemSecondaryContext, type CommandPaletteItem } from './commandPaletteModel';

const TYPE_LABELS: Record<string, string> = {
    page: '页面', space: '空间', project: '项目', requirement: '需求', task: '任务', bug: 'BUG',
    query_view: '视图', resource_calendar_view: '资源日历', create_requirement: '快捷操作', create_bug: '快捷操作',
};

export function CommandPaletteItemIcon({ item }: { item: CommandPaletteItem }) {
    const props = { size: 17, strokeWidth: 1.8 };
    if (item.type === 'page' && item.pageKey) {
        return <SidebarMenuItemIcon itemKey={item.pageKey} fallback={<LayoutDashboard {...props} />} />;
    }
    switch (item.type) {
        case 'create_requirement': return <Plus {...props} />;
        case 'create_bug': return <Bug {...props} />;
        case 'project': return <FolderKanban {...props} />;
        case 'requirement': return <SidebarMenuItemIcon itemKey="/project-space/requirements-v2" fallback={<Workflow {...props} />} />;
        case 'task': return <CheckSquare2 {...props} />;
        case 'bug': return <Bug {...props} />;
        case 'query_view': return <ListFilter {...props} />;
        case 'resource_calendar_view': return <CalendarDays {...props} />;
        default: return <LayoutDashboard {...props} />;
    }
}

function CommandResultIcon({ item, active }: { item: CommandPaletteItem; active: boolean }) {
    const layerClassName = 'absolute inset-0 flex items-center justify-center';
    return (
        <span data-command-result-icon aria-hidden="true" className={`relative flex size-7 shrink-0 items-center justify-center bg-transparent transition-[color] duration-150 motion-reduce:transition-none ${active ? '' : 'text-[var(--color-icon-icon-secondary,var(--app-text-muted))]'}`}>
            {active ? (
                <>
                    <span data-command-result-icon-gradient-layer="cyan" className={layerClassName} style={{ color: '#03d6c8' }}><CommandPaletteItemIcon item={item} /></span>
                    <span data-command-result-icon-gradient-layer="blue" className={layerClassName} style={{ color: '#0068ff', maskImage: 'linear-gradient(135deg, transparent 8%, #000 92%)', WebkitMaskImage: 'linear-gradient(135deg, transparent 8%, #000 92%)' }}><CommandPaletteItemIcon item={item} /></span>
                </>
            ) : <CommandPaletteItemIcon item={item} />}
        </span>
    );
}

function highlightCommandText(value: string, rawQuery: string): ReactNode {
    const query = rawQuery.trim();
    if (!query) return value;
    const index = value.toLocaleLowerCase().indexOf(query.toLocaleLowerCase());
    if (index < 0) return value;
    return <>{value.slice(0, index)}<mark className="bg-transparent font-semibold text-[var(--color-function-brand)]">{value.slice(index, index + query.length)}</mark>{value.slice(index + query.length)}</>;
}

function renderPriority(item: CommandPaletteItem): ReactNode {
    if (!item.priority) return null;
    if (item.type === 'bug') return renderBugSeverityTag(item.priority, item.priorityLabel);
    if (['requirement', 'task', 'project'].includes(item.type)) return renderEntityPriorityTag(item.priority, item.priorityLabel);
    return null;
}

function renderStatus(item: CommandPaletteItem): ReactNode {
    if (!item.status) return null;
    if (item.type === 'bug') return renderBugStatusTag(item.status, item.statusLabel);
    if (item.type === 'project') return renderProjectStatusTag(item.status);
    if (item.type === 'requirement') return renderRequirementQueryViewStatusTag(item.status, item.statusLabel || item.status);
    if (item.type === 'task') return renderTaskStatusTag(item.status, item.statusLabel);
    return null;
}

interface CommandResultRowProps {
    id: string;
    item: CommandPaletteItem;
    active: boolean;
    favorite: boolean;
    query: string;
    showFavorite?: boolean;
    favoritePending?: boolean;
    showOpenHint?: boolean;
    trailingLabel?: string;
    onMouseEnter: () => void;
    onActivate: () => void;
    onToggleFavorite: () => void;
}

export function CommandResultRow({
    id, item, active, favorite, query, showFavorite = true, favoritePending = false,
    showOpenHint = false, trailingLabel, onMouseEnter, onActivate, onToggleFavorite,
}: CommandResultRowProps) {
    const secondaryContext = commandItemSecondaryContext(item);
    const priorityTag = renderPriority(item);
    const statusTag = renderStatus(item);
    const disabled = Boolean(item.disabledReason);
    const activeClassName = active
        ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]'
        : disabled ? 'bg-transparent' : 'bg-transparent hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))]';

    return (
        <div data-command-result-row="true" onMouseEnter={onMouseEnter} className={`group flex h-[52px] w-full items-center rounded-lg transition-[background-color,color] duration-150 motion-reduce:transition-none ${disabled ? 'opacity-55' : ''} ${activeClassName}`}>
            <button
                id={id}
                data-command-result-row="true"
                type="button"
                role="option"
                aria-selected={active}
                aria-disabled={disabled}
                onClick={() => { if (!disabled) onActivate(); }}
                className={`flex h-[52px] min-w-0 flex-1 items-center gap-2 border-0 bg-transparent px-2 text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] ${disabled ? 'cursor-not-allowed' : 'cursor-pointer'}`}
            >
                <CommandResultIcon item={item} active={active} />
                <span className="flex min-w-0 flex-1 flex-col justify-center gap-0.5">
                    <span className="flex min-w-0 items-center gap-1.5 leading-[1.3]">
                        <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]" title={item.title}>{highlightCommandText(item.title, query)}</span>
                        {item.number && <span className="shrink-0 text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{highlightCommandText(item.number, query)}</span>}
                    </span>
                    <span className="flex min-w-0 items-center gap-2 leading-[1.3]">
                        <span className="flex min-w-0 flex-1 items-center gap-1 truncate text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                            <span className="shrink-0">{TYPE_LABELS[item.type]}</span>
                            {secondaryContext && <><span aria-hidden="true">·</span><span className="truncate" title={secondaryContext}>{highlightCommandText(secondaryContext, query)}</span></>}
                        </span>
                        {(priorityTag || statusTag) && <span data-command-result-tags className="flex shrink-0 items-center gap-1 [&>span]:!h-5 [&>span]:!px-1.5 [&>span]:!py-0.5 [&>span]:!text-[10px]">{priorityTag}{statusTag}</span>}
                    </span>
                </span>
                {trailingLabel && <span className="shrink-0 text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{trailingLabel}</span>}
                {showOpenHint && <kbd className="hidden shrink-0 rounded-1 border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-1.5 py-1 text-[10px] font-medium leading-none text-[var(--color-text-text-tertiary,var(--app-text-muted))] sm:block">↵ 打开</kbd>}
            </button>
            {showFavorite && item.kind === 'target' && (
                <button
                    type="button"
                    aria-label={favorite ? '取消收藏' : '收藏'}
                    title={favorite ? '取消收藏' : '收藏'}
                    disabled={favoritePending}
                    onClick={onToggleFavorite}
                    className={`mr-2 flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent transition-[background-color,color,opacity] duration-150 hover:bg-[var(--color-bg-primary,var(--app-surface))] focus-visible:opacity-100 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] disabled:cursor-wait disabled:opacity-55 motion-reduce:transition-none ${favorite ? 'text-[var(--color-function-star)] opacity-100' : active ? 'text-[var(--color-icon-icon-secondary,var(--app-text-muted))] opacity-100' : 'text-[var(--color-icon-icon-secondary,var(--app-text-muted))] opacity-0 group-hover:opacity-100 group-focus-within:opacity-100'}`}
                >
                    {favoritePending ? <ConcentricRing size={14} /> : <Star size={15} fill={favorite ? 'currentColor' : 'none'} />}
                </button>
            )}
        </div>
    );
}

export function CommandResultSkeletonRows() {
    return (
        <div aria-label="正在加载搜索结果" className="py-1">
            {Array.from({ length: 5 }, (_, index) => (
                <div key={index} data-command-result-skeleton className="flex h-[52px] items-center gap-2 px-2">
                    <Skeleton h={28} w={28} radius={6} />
                    <span className="flex min-w-0 flex-1 flex-col gap-1.5"><Skeleton h={13} w={index % 2 === 0 ? '58%' : '46%'} /><Skeleton h={11} w={index % 2 === 0 ? '38%' : '52%'} /></span>
                    <Skeleton h={20} w={44} radius={99} /><Skeleton h={20} w={52} radius={99} />
                </div>
            ))}
        </div>
    );
}

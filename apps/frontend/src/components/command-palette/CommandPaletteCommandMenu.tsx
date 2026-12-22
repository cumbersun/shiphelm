import {
    Bug, Check, CheckSquare2, Copy, ExternalLink, Hash, LayoutDashboard, Link2,
    Plus, Search, SquareTerminal, Star, Text, Workflow,
} from 'lucide-react';
import type { CommandPaletteItem } from './commandPaletteModel';
import type { CommandModeCommandId, CommandModeDefinition, UnifiedSlashOption } from './commandModeModel';
import { CommandPaletteItemIcon, CommandResultRow, CommandResultSkeletonRows } from './CommandPaletteResults';

function CommandIcon({ commandId }: { commandId: CommandModeCommandId }) {
    const props = { size: 17, strokeWidth: 1.8 };
    switch (commandId) {
        case 'copy_current_link': case 'copy_current_object_link': case 'copy_link': return <Link2 {...props} />;
        case 'copy_current_number': case 'copy_number': return <Hash {...props} />;
        case 'copy_current_title': case 'copy_title': return <Text {...props} />;
        case 'copy_current_reference': case 'copy_reference': return <Copy {...props} />;
        case 'toggle_current_favorite': case 'toggle_favorite': return <Star {...props} />;
        case 'open_current_object': case 'open_target': return <LayoutDashboard {...props} />;
        case 'open_target_new_tab': return <ExternalLink {...props} />;
        case 'create_requirement': return <Plus {...props} />;
        case 'create_bug': return <Bug {...props} />;
        case 'my_tasks': return <CheckSquare2 {...props} />;
        case 'my_bugs': return <Bug {...props} />;
        case 'my_requirements': return <Workflow {...props} />;
        case 'switch_space': return <LayoutDashboard {...props} />;
    }
}

interface CommandPaletteCommandMenuProps {
    selectedCommand: CommandModeDefinition | null;
    targetLoading: boolean;
    targetFailed: boolean;
    targetItems: CommandPaletteItem[];
    spaces: Array<{ id: string; name: string }>;
    options: Array<UnifiedSlashOption & { disabledReason?: string }>;
    sectionStarts: Map<string, string>;
    activeIndex: number;
    currentSpaceId?: string;
    query: string;
    pendingFavoriteKey: string | null;
    isFavorite: (item: CommandPaletteItem) => boolean;
    onRetry: () => void;
    onPoint: (index: number) => void;
    onRunTarget: (item: CommandPaletteItem) => void;
    onToggleFavorite: (item: CommandPaletteItem) => void;
    onRunSpace: (space: { id: string; name: string }) => void;
    onRunOption: (option: UnifiedSlashOption) => void;
}

export function CommandPaletteCommandMenu(props: CommandPaletteCommandMenuProps) {
    const { selectedCommand, targetLoading, targetFailed, targetItems, spaces, options, sectionStarts, activeIndex, currentSpaceId, query, pendingFavoriteKey, isFavorite, onRetry, onPoint, onRunTarget, onToggleFavorite, onRunSpace, onRunOption } = props;
    if (selectedCommand?.step === 'target') {
        if (targetLoading) return <CommandResultSkeletonRows />;
        if (targetFailed) return <div role="alert" className="flex min-h-[240px] flex-col items-center justify-center gap-2 text-center"><Search size={24} strokeWidth={1.5} aria-hidden="true" className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]" /><div className="text-[13px] font-medium text-[var(--app-text)]">对象搜索暂不可用</div><button type="button" onClick={onRetry} className="cursor-pointer rounded-md border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-transparent px-3 py-1.5 text-[12px] text-[var(--app-text)]">重试</button></div>;
        if (targetItems.length === 0) return <div className="flex min-h-[240px] flex-col items-center justify-center gap-2 text-center"><Search size={24} strokeWidth={1.5} aria-hidden="true" className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]" /><div className="text-[13px] font-medium text-[var(--app-text)]">没有可执行此操作的对象</div><div className="text-[12px] text-[var(--app-text-muted)]">输入当前空间内的名称或编号继续搜索</div></div>;
        return <>{targetItems.map((item, index) => {
            const favorite = isFavorite(item);
            return <CommandResultRow key={`${item.key}:${index}`} id={`command-mode-option-${index}`} item={item} active={index === activeIndex} favorite={favorite} favoritePending={pendingFavoriteKey === item.key} query={query} showFavorite={false} trailingLabel={selectedCommand.id === 'toggle_favorite' ? (favorite ? '取消收藏' : '收藏') : undefined} onMouseEnter={() => onPoint(index)} onActivate={() => onRunTarget(item)} onToggleFavorite={() => onToggleFavorite(item)} />;
        })}</>;
    }
    if (selectedCommand?.step === 'space') {
        if (spaces.length === 0) return <div className="flex min-h-[240px] flex-col items-center justify-center gap-2 text-center"><LayoutDashboard size={24} strokeWidth={1.5} aria-hidden="true" className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]" /><div className="text-[13px] font-medium text-[var(--app-text)]">没有找到空间</div><div className="text-[12px] text-[var(--app-text-muted)]">请尝试空间名称或标识</div></div>;
        return <>{spaces.map((space, index) => <button key={space.id} id={`command-mode-option-${index}`} type="button" role="option" aria-selected={index === activeIndex} onMouseEnter={() => onPoint(index)} onClick={() => onRunSpace(space)} className={`flex min-h-12 w-full cursor-pointer items-center gap-3 rounded-lg border-0 px-3 text-left transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] active:scale-[0.96] ${index === activeIndex ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]' : 'bg-transparent hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))]'}`}><span className="flex size-7 items-center justify-center text-[var(--app-text-muted)]"><LayoutDashboard size={17} strokeWidth={1.8} /></span><span className="min-w-0 flex-1 truncate text-[13px] font-medium text-[var(--app-text)]">{space.name}</span>{space.id === currentSpaceId && <span className="inline-flex items-center gap-1 text-[11px] text-[var(--app-text-muted)]"><Check size={13} />当前</span>}</button>)}</>;
    }
    if (options.length === 0) return <div className="flex min-h-[240px] flex-col items-center justify-center gap-2 text-center"><SquareTerminal size={24} strokeWidth={1.5} aria-hidden="true" className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]" /><div className="text-[13px] font-medium text-[var(--app-text)]">没有找到操作</div><div className="text-[12px] text-[var(--app-text-muted)]">试试“需求”“新建”“复制”“收藏”或“切换空间”</div></div>;
    return <>{options.map((option, index) => {
        const section = sectionStarts.get(option.id);
        return <div key={option.id}>{section && <div className="px-2 pb-1 pt-3 text-[12px] font-medium text-[var(--color-text-text-secondary,var(--app-text-muted))]">{section}</div>}<button id={`command-mode-option-${index}`} type="button" role="option" aria-selected={index === activeIndex} aria-disabled={Boolean(option.disabledReason)} disabled={Boolean(option.disabledReason)} onMouseEnter={() => onPoint(index)} onClick={() => onRunOption(option)} className={`flex min-h-12 w-full items-center gap-2 rounded-lg border-0 px-2 py-1.5 text-left transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] ${option.disabledReason ? 'cursor-not-allowed bg-transparent opacity-55' : `cursor-pointer active:scale-[0.96] ${index === activeIndex ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]' : 'bg-transparent hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))]'}`}`}><span className="flex size-7 shrink-0 items-center justify-center text-[var(--color-icon-icon-secondary,var(--app-text-muted))]">{option.kind === 'scope' ? <CommandPaletteItemIcon item={{ key: option.id, kind: 'target', type: option.scope, title: option.title, score: 0 }} /> : <CommandIcon commandId={option.id} />}</span><span className="min-w-0 flex-1"><span className="block truncate text-[13px] font-medium text-[var(--app-text)]">{option.title}</span><span className="mt-0.5 block truncate text-[11px] text-[var(--app-text-muted)]">{option.disabledReason || option.description}</span></span>{option.kind === 'scope' ? <span className="shrink-0 text-[11px] text-[var(--app-text-muted)]">限定搜索</span> : option.step !== 'immediate' && <span className="shrink-0 text-[11px] text-[var(--app-text-muted)]">继续选择</span>}{index === activeIndex && <kbd className="hidden rounded-1 border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-1.5 py-0.5 text-[10px] leading-none text-[var(--app-text-muted)] sm:block">↵</kbd>}</button></div>;
    })}</>;
}

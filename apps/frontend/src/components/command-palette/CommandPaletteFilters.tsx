import type { KeyboardEvent, MutableRefObject, RefObject } from 'react';
import { Check, ChevronDown, UserRound, X } from 'lucide-react';
import { SLASH_SCOPE_OPTIONS, type CommandSearchScope } from './commandPaletteModel';
import type { CommandPaletteFilter, CommandPalettePerson } from './useCommandPaletteController';

export const SCOPE_LABELS: Record<CommandSearchScope, string> = {
    requirement: '需求', task: '任务', bug: 'BUG', project: '项目', query_view: '查询视图', resource_calendar_view: '资源日历',
};

export const STATUS_OPTIONS: Record<CommandSearchScope, Array<{ value: string; label: string }>> = {
    requirement: [{ value: 'in_progress', label: '处理中' }, { value: 'completed', label: '已完成' }, { value: 'terminated', label: '已终止' }],
    task: [{ value: 'pending', label: '待处理' }, { value: 'in_progress', label: '处理中' }, { value: 'completed', label: '已完成' }, { value: 'skipped', label: '已跳过' }],
    bug: [
        { value: 'new', label: '新建' }, { value: 'handling', label: '处理中' }, { value: 'resolved', label: '已解决' },
        { value: 'verifying', label: '验证中' }, { value: 'closed', label: '已关闭' }, { value: 'reopened', label: '重新打开' },
        { value: 'rejected', label: '已拒绝' }, { value: 'suspended', label: '已挂起' },
    ],
    project: [{ value: 'planning', label: '规划中' }, { value: 'in_progress', label: '进行中' }, { value: 'completed', label: '已完成' }],
    query_view: [], resource_calendar_view: [],
};

export const PRIORITY_OPTIONS: Record<CommandSearchScope, Array<{ value: string; label: string }>> = {
    requirement: ['P0', 'P1', 'P2', 'P3'].map((value) => ({ value, label: value })),
    task: ['P0', 'P1', 'P2', 'P3'].map((value) => ({ value, label: value })),
    project: ['P0', 'P1', 'P2', 'P3'].map((value) => ({ value, label: value })),
    bug: [
        { value: 'blocker', label: 'P0 · 致命' }, { value: 'critical', label: 'P1 · 严重' },
        { value: 'major', label: 'P2 · 主要' }, { value: 'minor', label: 'P3 · 次要' }, { value: 'trivial', label: 'P4 · 轻微' },
    ],
    query_view: [], resource_calendar_view: [],
};

interface ScopeSelectorProps {
    scope: CommandSearchScope;
    open: boolean;
    activeIndex: number;
    triggerRef: RefObject<HTMLButtonElement>;
    optionRefs: MutableRefObject<Array<HTMLButtonElement | null>>;
    onToggle: () => void;
    onTriggerKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
    onOptionKeyDown: (event: KeyboardEvent<HTMLButtonElement>, index: number) => void;
    onSelect: (scope: CommandSearchScope) => void;
    onClear: () => void;
}

export function CommandPaletteScopeSelector({ scope, open, activeIndex, triggerRef, optionRefs, onToggle, onTriggerKeyDown, onOptionKeyDown, onSelect, onClear }: ScopeSelectorProps) {
    return (
        <>
            <span className="inline-flex h-7 shrink-0 items-center overflow-hidden rounded-md border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-tertiary,var(--app-surface-alt))] text-[12px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                <button ref={triggerRef} type="button" aria-label={`当前仅搜索${SCOPE_LABELS[scope]}，点击切换`} aria-expanded={open} aria-controls="command-palette-scope-options" aria-haspopup="listbox" onClick={onToggle} onKeyDown={onTriggerKeyDown} className="inline-flex h-full cursor-pointer items-center gap-1 border-0 bg-transparent py-0 pl-2 pr-1 text-inherit focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px]">
                    <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">/</span>{SCOPE_LABELS[scope]}<ChevronDown size={12} />
                </button>
                <button type="button" aria-label="取消类型限定" onClick={onClear} className="flex size-7 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--app-text-muted)] hover:text-[var(--app-text)]"><X size={12} /></button>
            </span>
            {open && (
                <div id="command-palette-scope-options" role="listbox" aria-label="搜索类型" className="absolute left-10 top-[46px] z-20 w-44 rounded-lg border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-layer-1,var(--app-surface))] p-1 shadow-[0_4px_14px_var(--app-shadow-pop)]">
                    {SLASH_SCOPE_OPTIONS.map((option, optionIndex) => (
                        <button ref={(node) => { optionRefs.current[optionIndex] = node; }} key={option.scope} type="button" role="option" aria-selected={option.scope === scope} tabIndex={optionIndex === activeIndex ? 0 : -1} onKeyDown={(event) => onOptionKeyDown(event, optionIndex)} onClick={() => onSelect(option.scope)} className={`flex h-9 w-full cursor-pointer items-center justify-between rounded-md border-0 px-2 text-left text-[13px] text-[var(--app-text)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] ${optionIndex === activeIndex ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]' : 'bg-transparent hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))]'}`}>
                            <span>{option.command}</span>{option.scope === scope && <Check size={14} />}
                        </button>
                    ))}
                </div>
            )}
        </>
    );
}

interface StructuredFiltersProps {
    scope: CommandSearchScope;
    statuses: string[];
    priorities: string[];
    person: CommandPalettePerson;
    openFilter: CommandPaletteFilter;
    filterIndex: number;
    activeFilterCount: number;
    statusCounts: Map<string, number>;
    priorityCounts: Map<string, number>;
    hasFacets: boolean;
    searchFetching: boolean;
    personQuery: string;
    personOptions: Array<{ id: string; name: string }>;
    personLoading: boolean;
    personTriggerRef: RefObject<HTMLButtonElement>;
    personOptionRefs: MutableRefObject<Array<HTMLButtonElement | null>>;
    onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => void;
    onTogglePopover: (kind: 'status' | 'priority') => void;
    onPointOption: (index: number) => void;
    onToggleValue: (kind: 'status' | 'priority', value: string) => void;
    onTogglePerson: () => void;
    onClear: () => void;
    onPersonQueryChange: (value: string) => void;
    onPersonSearchKeyDown: (event: KeyboardEvent<HTMLInputElement>) => void;
    onPersonOptionKeyDown: (event: KeyboardEvent<HTMLButtonElement>, index: number) => void;
    onSelectPerson: (person: { id: string; name: string }) => void;
}

export function CommandPaletteStructuredFilters(props: StructuredFiltersProps) {
    const { scope, statuses, priorities, person, openFilter, filterIndex, activeFilterCount, statusCounts, priorityCounts, hasFacets, searchFetching, personQuery, personOptions, personLoading, personTriggerRef, personOptionRefs, onKeyDown, onTogglePopover, onPointOption, onToggleValue, onTogglePerson, onClear, onPersonQueryChange, onPersonSearchKeyDown, onPersonOptionKeyDown, onSelectPerson } = props;
    return (
        <div onKeyDown={onKeyDown} className="relative flex min-h-11 shrink-0 items-center gap-2 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-4">
            <span className="text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">筛选</span>
            {(['status', 'priority'] as const).map((kind) => {
                const values = kind === 'status' ? statuses : priorities;
                const label = kind === 'status' ? '状态' : '优先级';
                return <button key={kind} type="button" onClick={() => onTogglePopover(kind)} className={`inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-solid px-2 text-[12px] ${values.length ? 'border-[var(--color-line-border-primary,var(--app-border))] bg-[var(--color-bg-tertiary,var(--app-surface-alt))] text-[var(--app-text)]' : 'border-[var(--color-line-border-subtle,var(--app-border))] bg-transparent text-[var(--app-text-muted)]'}`}>{label}{values.length > 0 && <span>· {values.length}</span>}<ChevronDown size={12} /></button>;
            })}
            {scope !== 'project' && <button ref={personTriggerRef} type="button" aria-expanded={openFilter === 'person'} aria-controls="command-palette-person-options" aria-haspopup="listbox" onClick={onTogglePerson} className={`inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-solid px-2 text-[12px] ${person ? 'border-[var(--color-line-border-primary,var(--app-border))] bg-[var(--color-bg-tertiary,var(--app-surface-alt))] text-[var(--app-text)]' : 'border-[var(--color-line-border-subtle,var(--app-border))] bg-transparent text-[var(--app-text-muted)]'}`}><UserRound size={12} />{person?.name ?? (scope === 'requirement' ? '参与人' : '负责人')}<ChevronDown size={12} /></button>}
            {activeFilterCount > 0 && <button type="button" onClick={onClear} className="ml-auto cursor-pointer border-0 bg-transparent text-[11px] text-[var(--app-text-muted)] hover:text-[var(--app-text)]">清除</button>}
            {(openFilter === 'status' || openFilter === 'priority') && (
                <div className="absolute left-14 top-[38px] z-20 w-60 rounded-lg border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-layer-1,var(--app-surface))] p-1 shadow-[0_4px_14px_var(--app-shadow-pop)]">
                    {(openFilter === 'status' ? STATUS_OPTIONS[scope] : PRIORITY_OPTIONS[scope]).map((option, optionIndex) => {
                        const selected = (openFilter === 'status' ? statuses : priorities).includes(option.value);
                        const count = (openFilter === 'status' ? statusCounts : priorityCounts).get(option.value) ?? 0;
                        return <button key={option.value} type="button" disabled={!selected && !searchFetching && hasFacets && count === 0} onMouseEnter={() => onPointOption(optionIndex)} onClick={() => onToggleValue(openFilter, option.value)} className={`flex h-9 w-full cursor-pointer items-center gap-2 rounded-md border-0 px-2 text-left text-[13px] text-[var(--app-text)] disabled:cursor-default disabled:opacity-35 ${filterIndex === optionIndex ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]' : 'bg-transparent hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))]'}`}><span className={`flex size-4 items-center justify-center rounded border border-solid ${selected ? 'border-[var(--color-function-brand)] bg-[var(--color-function-brand)] text-white' : 'border-[var(--color-line-border-subtle,var(--app-border))]'}`}>{selected && <Check size={11} />}</span><span className="flex-1">{option.label}</span>{hasFacets && <span className="text-[11px] text-[var(--app-text-muted)]">{count}</span>}</button>;
                    })}
                </div>
            )}
            {openFilter === 'person' && scope !== 'project' && (
                <div id="command-palette-person-options" className="absolute right-4 top-[38px] z-20 w-64 max-w-[calc(100vw-64px)] rounded-lg border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-layer-1,var(--app-surface))] p-1 shadow-[0_4px_14px_var(--app-shadow-pop)]">
                    <div className="p-1"><input autoFocus aria-label="搜索当前空间成员" value={personQuery} onChange={(event) => onPersonQueryChange(event.target.value)} onKeyDown={onPersonSearchKeyDown} placeholder="搜索当前空间成员" className="h-8 w-full rounded-md border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-transparent px-2 text-[12px] outline-none focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px]" /></div>
                    <div role="listbox" aria-label="当前空间成员">{personOptions.map((option, optionIndex) => <button ref={(node) => { personOptionRefs.current[optionIndex] = node; }} key={option.id} type="button" role="option" aria-selected={person?.id === option.id} onKeyDown={(event) => onPersonOptionKeyDown(event, optionIndex)} onClick={() => onSelectPerson(option)} className="flex h-9 w-full cursor-pointer items-center justify-between rounded-md border-0 bg-transparent px-2 text-[13px] hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px]"><span className="truncate">{option.name}</span>{person?.id === option.id && <Check size={14} />}</button>)}</div>
                    {personLoading && <div className="px-2 py-2 text-[11px] text-[var(--app-text-muted)]">搜索中…</div>}
                    {!personLoading && personOptions.length === 0 && <div className="px-2 py-3 text-center text-[11px] text-[var(--app-text-muted)]">无匹配人员</div>}
                </div>
            )}
        </div>
    );
}

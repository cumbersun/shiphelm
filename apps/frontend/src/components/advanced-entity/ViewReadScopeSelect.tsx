import { useFilterDropdown } from './FilterEditingContext';
import { useState, useRef, useEffect, useLayoutEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Avatar, Button, Checkbox, Tabs } from '@gate/gate-ui';
import { Popover } from '@gate/popover';
import { SelectedUserPill } from '@/ui/SelectedUserPill';
import { EmptyState } from '@/ui/EmptyState';
import { InlineLoading } from '@/ui/InlineLoading';
import { SearchInput } from '@/ui/SearchInput';
import { IconChevronDown, IconChevronRight, IconX } from '@/ui/icons';
import type { UserPickerOption } from '@/ui/userSelectOptions';
import { fetchViewManagementCatalog } from '@/api/queryViewManagementApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { viewCatalogKey } from './useViewManagementData';
import { ViewFieldHelp } from './ViewFieldHelp';
import { buildViewReadScopeOptions, visibleViewReadScopeBusinesses, normalizeViewReadScopeBusinessIds, viewReadScopeBusinessSelection, toggleViewReadScopeBusiness } from './viewReadScopeOptions';

export function ViewReadScopeSelect({ spaceId, compact = false, people, memberIds, businessIds, disabled, loading, onChange }: {
    spaceId?: string;
    compact?: boolean;
    people: UserPickerOption[]; memberIds: string[]; businessIds: string[]; disabled?: boolean; loading: boolean;
    onChange: (members: string[], businesses: string[]) => void;
}) {
    const userId = useCurrentUserStore(state => state.user?.userId);
    const catalog = useQuery({ queryKey: viewCatalogKey(spaceId, userId), queryFn: () => fetchViewManagementCatalog(spaceId!), enabled: Boolean(spaceId), refetchOnWindowFocus: false });
    const [opened, setOpened] = useState(false);
    const [tab, setTab] = useState<string>('people');
    const [keyword, setKeyword] = useState('');
    const dropdown = useFilterDropdown(() => { setOpened(false); setKeyword(''); dropdown.onOpenChange(false); });
    useEffect(() => { dropdown.onOpenChange(opened && !disabled); }, [opened, disabled]);
    const [expanded, setExpanded] = useState<Set<string>>(new Set());
    const triggerRef = useRef<HTMLDivElement>(null);
    const rootRef = useRef<HTMLDivElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [panelHeight, setPanelHeight] = useState(380);
    useLayoutEffect(() => {
        if (!opened) return;
        const updateHeight = () => {
            const trigger = triggerRef.current;
            if (!trigger) return;
            const modalTop = trigger.closest('.mantine-Modal-body')?.getBoundingClientRect().top ?? 0;
            setPanelHeight(Math.max(0, Math.min(380, trigger.getBoundingClientRect().top - Math.max(0, modalTop) - 12)));
        };
        updateHeight();
        window.addEventListener('resize', updateHeight);
        window.addEventListener('scroll', updateHeight, true);
        return () => {
            window.removeEventListener('resize', updateHeight);
            window.removeEventListener('scroll', updateHeight, true);
        };
    }, [opened]);
    useEffect(() => {
        if (!opened) return;
        const closeOutside = (event: PointerEvent) => {
            if (!(event.target instanceof Node) || rootRef.current?.contains(event.target) || panelRef.current?.contains(event.target)) return;
            setOpened(false);
            setKeyword('');
        };
        document.addEventListener('pointerdown', closeOutside, true);
        return () => document.removeEventListener('pointerdown', closeOutside, true);
    }, [opened]);
    const businesses = buildViewReadScopeOptions(catalog.data?.businesses ?? [], businessIds);
    const selectedBusinessIds = normalizeViewReadScopeBusinessIds(businesses, businessIds);
    const query = keyword.trim().toLocaleLowerCase();
    const visiblePeople = people.filter(person => !person.value.startsWith('group:') && person.label.toLocaleLowerCase().includes(query));
    const legacyGroups = people.filter(person => person.value.startsWith('group:') && person.label.toLocaleLowerCase().includes(query));
    const visibleBusinesses = visibleViewReadScopeBusinesses(businesses, expanded, keyword);
    const labels = [...selectedBusinessIds.map(id => businesses.find(option => option.id === id)?.pathLabel ?? '已失效的业务线'), ...memberIds.map(id => people.find(person => person.value === id)?.label ?? '已选人员')];
    const changeOpened = (next: boolean) => { setOpened(next); if (!next) setKeyword(''); };
    const toggleMember = (id: string) => onChange(memberIds.includes(id) ? memberIds.filter(value => value !== id) : [...memberIds, id], selectedBusinessIds);
    const toggleBusiness = (id: string) => onChange(memberIds, toggleViewReadScopeBusiness(businesses, businessIds, id));
    const personRow = (person: UserPickerOption) => <label key={person.value} className="flex min-h-10 cursor-pointer items-center gap-2 rounded-md px-3 py-1.5 hover:bg-[var(--color-cmpt-component-hover)] has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-50">
        <Checkbox size={16} aria-label={`选择人员：${person.label}`} checked={memberIds.includes(person.value)} disabled={disabled || person.disabled} onChange={() => toggleMember(person.value)} className="shrink-0" />
        <Avatar size={24} name={person.label} src={person.avatarUrl} rounded autoContrast bg="var(--color-cmpt-component-hover)" className="shrink-0">{person.avatarUrl ? undefined : person.label.slice(0, 1)}</Avatar>
        <span className="min-w-0 flex-1 truncate text-[13px]" title={person.label}>{person.label}</span>
    </label>;
    const panel = <div ref={panelRef} data-testid="view-read-scope-panel" className="flex flex-col overflow-hidden rounded-lg border border-solid border-[var(--color-line-border-subtle)] bg-[var(--color-bg-primary)] text-[var(--color-text-text-primary)] shadow-lg" style={{ width: 'min(440px, calc(100vw - 32px))', maxHeight: panelHeight }}
        onFocusCapture={event => event.target.setAttribute('data-mantine-stop-propagation', 'true')}
        onKeyDownCapture={event => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); changeOpened(false); triggerRef.current?.focus(); } }}>
        <div className="shrink-0 p-2"><SearchInput autoFocus aria-label="搜索可见范围" placeholder="搜索" value={keyword} onChange={event => setKeyword(event.currentTarget.value)} data-mantine-stop-propagation="true" /></div>
        <Tabs type="primary" size="sm" value={tab} onChange={value => setTab(value ?? 'people')} removeTabsPx removeAnimation aria-label="可见范围类型" className="box-border w-full shrink-0 px-3" styles={{ list: { width: '100%', borderBottom: '1px solid var(--color-line-border-subtle)' } }}>
            <Tabs.List><Tabs.Tab value="people">人员</Tabs.Tab><Tabs.Tab value="business">业务线</Tabs.Tab></Tabs.List>
        </Tabs>
        <div className="max-h-[280px] min-h-0 overflow-y-auto p-1" role="tabpanel" aria-label={tab === 'people' ? '人员' : '业务线'}>
            {tab === 'people' ? <>
                {visiblePeople.map(personRow)}
                {loading ? <div className="p-3"><InlineLoading />正在加载人员…</div> : !visiblePeople.length ? <EmptyState variant="compact" className="h-24 justify-center px-3 text-center" label="暂无匹配人员" /> : null}
            </> : <>
                {visibleBusinesses.map(option => {
                    const selection = viewReadScopeBusinessSelection(businesses, selectedBusinessIds, option.id);
                    return <div key={option.id} className="flex min-h-10 items-center gap-1 rounded-md pr-2 hover:bg-[var(--color-cmpt-component-hover)]" style={{ paddingInlineStart: 4 + option.depth * 24 }}>
                    {businesses.some(child => child.parentId === option.id) ? <button type="button" aria-label={`${expanded.has(option.id) || query ? '收起' : '展开'}业务线：${option.label}`} aria-expanded={Boolean(query) || expanded.has(option.id)} disabled={Boolean(query)} className="inline-flex size-6 shrink-0 items-center justify-center rounded border-0 bg-transparent p-0" onClick={() => setExpanded(current => { const next = new Set(current); if (next.has(option.id)) next.delete(option.id); else next.add(option.id); return next; })}>
                        {expanded.has(option.id) || query ? <IconChevronDown size={14} aria-hidden="true" /> : <IconChevronRight size={14} aria-hidden="true" />}
                    </button> : <span className="w-6 shrink-0" />}
                    <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 py-1.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-50">
                        <Checkbox size={16} aria-label={`选择业务线：${option.pathLabel}`} {...selection} aria-checked={selection.indeterminate ? 'mixed' : selection.checked} disabled={disabled || (option.unavailable && !businessIds.includes(option.id))} onChange={() => toggleBusiness(option.id)} className="shrink-0" />
                        <span className="min-w-0 flex-1 truncate text-[13px]" title={option.pathLabel}>{option.label}</span>
                        {option.memberCount !== undefined ? <span className="text-[12px] text-[var(--color-text-text-tertiary)]">{option.memberCount} 人</span> : null}
                    </label>
                </div>; })}
                {Boolean(spaceId) && catalog.isPending ? <div className="p-3"><InlineLoading />正在加载业务线…</div> : catalog.isError ? <div role="alert" className="p-3 text-[12px] text-[var(--color-function-error)]">业务线加载失败<Button type="text" size="xs" onClick={() => void catalog.refetch()}>重试</Button></div> : !visibleBusinesses.length ? <EmptyState variant="compact" className="h-24 justify-center px-3 text-center" label="暂无匹配业务线" /> : null}
                {legacyGroups.length ? <><div className="px-3 pt-2 text-[12px] text-[var(--color-text-text-tertiary)]">历史团队授权</div>{legacyGroups.map(personRow)}</> : null}
            </>}
        </div>
    </div>;
    return <div ref={rootRef} className="flex flex-col gap-2">
        <div className="flex items-center justify-between">
            <div className="flex items-center gap-1">
                <span>成员</span>
                <ViewFieldHelp label="成员">勾选一级业务线包含现有及后续新增的二级业务线；取消某个二级后，按剩余二级授权。成员变化后权限自动同步。</ViewFieldHelp>
            </div>
            <span className="text-[12px] text-[var(--color-text-text-tertiary)]">仅查看</span>
        </div>
        <Popover mode="controlled" opened={opened && !disabled} onOpenChange={changeOpened} disabled={disabled} content={panel} withinPortal zIndex={1500} position="top-start" flip={false} offset={4}>
            <div data-testid="view-read-scope-trigger" className={`flex ${compact ? 'min-h-8' : 'min-h-10'} items-center rounded-[8px] bg-[var(--color-cmpt-input)]`}>
                <div ref={triggerRef} role="button" tabIndex={disabled ? -1 : 0} aria-disabled={disabled || undefined} aria-label="选择业务线或人员" aria-expanded={opened && !disabled} onClick={() => { if (!disabled) changeOpened(!opened); }}
                    onKeyDown={event => { if (event.target === event.currentTarget && !disabled && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); changeOpened(!opened); } }} className={`flex ${compact ? 'min-h-8 py-1' : 'min-h-10 py-1.5'} min-w-0 flex-1 cursor-pointer items-center gap-2 border-0 bg-transparent px-3 text-start text-[13px] disabled:cursor-not-allowed disabled:opacity-50`}>
                    <span className={`flex min-w-0 flex-1 flex-wrap items-center gap-1 ${labels.length ? '' : 'text-[var(--color-text-text-tertiary)]'}`} title={labels.join('、')}>
                        {labels.length ? <>
                            {selectedBusinessIds.map(id => <SelectedUserPill key={`business:${id}`} withAvatar={false} maxWidth={240} disabled={disabled}
                                person={{ value: id, label: businesses.find(option => option.id === id)?.pathLabel ?? '已失效的业务线' }}
                                onRemove={() => onChange(memberIds, selectedBusinessIds.filter(businessId => businessId !== id))} />)}
                            {memberIds.map(id => {
                                const person = people.find(option => option.value === id);
                                const label = person?.label ?? '已选人员';
                                return <SelectedUserPill key={`member:${id}`} person={person ?? { value: id, label }} disabled={disabled}
                                    onRemove={() => onChange(memberIds.filter(memberId => memberId !== id), selectedBusinessIds)} />;
                            })}
                        </> : '请选择业务线或人员'}
                    </span><IconChevronDown size={14} aria-hidden="true" />
                </div>
                {labels.length ? <button type="button" aria-label="清空已选范围" disabled={disabled} onClick={() => onChange([], [])} className="mr-2 inline-flex size-5 shrink-0 items-center justify-center rounded-full border-0 bg-transparent text-[var(--color-text-text-tertiary)]"><IconX size={14} aria-hidden="true" /></button> : null}
            </div>
        </Popover>
    </div>;
}

import { useEffect, useRef, useState, type ElementRef } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { Button, Checkbox, Tooltip } from '@gate/gate-ui';
import { SearchInput } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconArchive, IconCalendar, IconChevronRight, IconFileDescription, IconLayoutDashboard, IconMail, IconPlus, IconUser } from '@/ui/icons';
import { ManagementFilterIcon } from '@/components/advanced-entity/ManagementToolbarIcons';
import { ManagementDateRangePicker } from '@/components/advanced-entity/ManagementDatePicker';
import { AppliedFilterSummary } from '@/components/advanced-entity/AppliedFilterSummary';
import { useFilterPopoverLayers } from '@/components/advanced-entity/useFilterPopoverLayers';
import type { EntityFieldDef, FilterCondition, FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';
import { announcementTypeOptions } from './announcementPresentation';
import type { NotificationFilters } from '@/api/notificationsApi';
import '@/components/advanced-entity/AdvancedFilterPopover.css';

export const notificationObjectTypes = [{ value: 'requirement', label: '需求' }, { value: 'task', label: '任务' }, { value: 'bug', label: 'Bug' }, { value: 'project', label: '项目' }, { value: 'mission', label: '独立任务' }, { value: 'feedback', label: '反馈' }];
type Field = 'announcementTypes' | 'projectIds' | 'authorIds' | 'dates' | 'objectTypes' | 'unread' | 'includeArchived';
export type NotificationFilterEditing = Field | 'menu' | undefined;
type Props = {
    value: NotificationFilters; projects: Record<string, string>; authors?: Record<string, string>;
    editing: NotificationFilterEditing; onEdit: (field: NotificationFilterEditing) => void;
    onApply: (change: Partial<NotificationFilters>) => void;
};
const fields = [
    { key: 'projectIds', label: '项目', Icon: IconLayoutDashboard },
    { key: 'authorIds', label: '发送人', Icon: IconUser },
    { key: 'dates', label: '时间范围', Icon: IconCalendar },
    { key: 'announcementTypes', label: '公告类型', Icon: IconFileDescription },
    { key: 'objectTypes', label: '事项类型', Icon: IconFileDescription },
    { key: 'unread', label: '仅看未读', Icon: IconMail },
    { key: 'includeArchived', label: '包含已归档消息', Icon: IconArchive },
] as const;
export const clearNotificationFilters: Partial<NotificationFilters> = { projectId: '', authorId: '', objectType: '', projectIds: [], authorIds: [], objectTypes: [], announcementTypes: [], startAt: undefined, endAt: undefined, unread: false, includeArchived: false };
function selectedValues(value: NotificationFilters, field: Field): string[] {
    if (field === 'announcementTypes') return value.announcementTypes ?? [];
    if (field === 'projectIds') return value.projectIds ?? (value.projectId ? [value.projectId] : []);
    if (field === 'authorIds') return value.authorIds ?? (value.authorId ? [value.authorId] : []);
    if (field === 'objectTypes') return value.objectTypes ?? (value.objectType ? [value.objectType] : []);
    if (field === 'dates') return value.startAt || value.endAt ? ['range'] : [];
    return value[field] ? ['true'] : [];
}
function optionsFor(field: Field, projects: Props['projects'], authors: Props['authors'] = {}) {
    if (field === 'announcementTypes') return announcementTypeOptions;
    if (field === 'objectTypes') return notificationObjectTypes;
    return Object.entries(field === 'projectIds' ? projects : authors).map(([value, label]) => ({ value, label: label || '未命名用户' }));
}
function clearField(field: Field): Partial<NotificationFilters> {
    if (field === 'dates') return { startAt: undefined, endAt: undefined };
    if (field === 'unread' || field === 'includeArchived') return { [field]: false };
    return { [field]: [], ...(field === 'projectIds' ? { projectId: '' } : field === 'authorIds' ? { authorId: '' } : field === 'objectTypes' ? { objectType: '' } : {}) };
}
function localDate(value: number) {
    const date = new Date(value);
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
}

/** Same summary primitive as requirement management; each condition can be edited or removed. */
export function NotificationFilterSummary({ value, projects, authors, onEdit, onApply }: Omit<Props, 'editing'>) {
    const active = fields.filter(field => selectedValues(value, field.key).length && !(field.key === 'includeArchived' && value.scope === 'archived'));
    if (!active.length) return null;
    const definitions: EntityFieldDef[] = active.map(field => ({ key: field.key, label: field.label,
        type: field.key === 'dates' ? 'date' : field.key === 'authorIds' ? 'user' : 'enum', operators: [field.key === 'dates' ? 'between' : 'in'],
        filterIcon: <field.Icon size={14} stroke={1.5} />, options: field.key === 'unread' || field.key === 'includeArchived' ? [{ value: 'true', label: '是' }] : optionsFor(field.key, projects, authors),
    }));
    const group: FilterGroup = { type: 'group', logic: 'and', children: active.map(field => ({ type: 'condition', field: field.key, op: field.key === 'dates' ? 'between' : 'in',
        value: field.key === 'dates' ? [value.startAt ? localDate(value.startAt) : '', value.endAt ? localDate(value.endAt - 1) : ''] : selectedValues(value, field.key),
    } as FilterCondition)) };
    return <div className="notification-filter-summary">
        <AppliedFilterSummary fields={definitions} value={group} onEdit={path => onEdit(active[path[0]]?.key ?? 'menu')}
            onRemove={path => onApply(clearField(active[path[0]].key))} onClear={() => onApply(clearNotificationFilters)} />
        <button className="notification-icon-button" type="button" aria-label="添加筛选条件" onClick={() => onEdit('menu')}><IconPlus size={14} /></button>
    </div>;
}

/** Linear-style field menu and searchable multi-select submenu. Selections apply immediately. */
export function NotificationFilter({ value, projects, authors = {}, editing, onEdit, onApply }: Props) {
    const [search, setSearch] = useState('');
    const [optionSearch, setOptionSearch] = useState('');
    const triggerRefs = useRef<Partial<Record<Field, HTMLButtonElement | null>>>({});
    const pointerOpening = useRef(false);
    const { nested, escapeFromNested, setNestedOpen } = useFilterPopoverLayers(Boolean(editing));
    const closeSubmenu = () => { if (editing && editing !== 'menu') triggerRefs.current[editing]?.focus(); onEdit('menu'); };
    useEffect(() => {
        setOptionSearch('');
        if (!editing) setSearch('');
        if (editing && editing !== 'menu') setNestedOpen('notification-field', true, closeSubmenu);
        return () => setNestedOpen('notification-field', false);
    }, [editing, setNestedOpen]);
    const count = fields.filter(field => selectedValues(value, field.key).length && !(field.key === 'includeArchived' && value.scope === 'archived')).length;
    const openField = (field: Field, pointer: boolean) => { pointerOpening.current = pointer; onEdit(field); };
    return <Popover.Root open={Boolean(editing)} onOpenChange={next => { if (!next && escapeFromNested.current) return; onEdit(next ? 'menu' : undefined); }}>
        <Tooltip label={count ? `筛选消息 · 已应用 ${count} 项` : '筛选消息'}>
            <Popover.Trigger asChild><button type="button" aria-label="筛选消息" data-filter-active={count > 0 || undefined}
                className={`notification-icon-button ${count ? 'is-active' : ''}`}><ManagementFilterIcon /></button></Popover.Trigger>
        </Tooltip>
        <Popover.Portal><Popover.Content className="notification-filter-menu" aria-label="筛选消息" side="bottom" align="start" sideOffset={6} collisionPadding={12}
            onOpenAutoFocus={event => { if (editing !== 'menu') event.preventDefault(); }}
            onFocusOutside={event => event.preventDefault()} onPointerDownOutside={event => {
                const target = event.detail.originalEvent.target;
                if (nested.current.has('notification-calendar') || (target instanceof Element && target.closest('.notification-filter-menu'))) event.preventDefault();
                else { event.preventDefault(); onEdit(undefined); }
            }}>
            <div className="notification-filter-menu-search"><SearchInput aria-label="搜索筛选项" placeholder="添加筛选…" value={search} onChange={event => setSearch(event.currentTarget.value)} onClear={() => setSearch('')} /></div>
            <div className="notification-filter-menu-items">
                {fields.filter(field => field.label.includes(search.trim()) && !(field.key === 'includeArchived' && value.scope === 'archived')).map(field => {
                    const selected = selectedValues(value, field.key);
                    const toggle = field.key === 'unread' || field.key === 'includeArchived';
                    const row = <button ref={element => { triggerRefs.current[field.key] = element; }} type="button" className="notification-filter-menu-item"
                        data-active={editing === field.key || undefined} aria-label={field.label} aria-haspopup={toggle ? undefined : 'dialog'} aria-expanded={toggle ? undefined : editing === field.key}
                        onPointerEnter={toggle ? undefined : () => openField(field.key, true)}
                        onClick={() => toggle ? onApply({ [field.key]: !selected.length }) : openField(field.key, false)}
                        onKeyDown={event => { if (!toggle && event.key === 'ArrowRight') { event.preventDefault(); openField(field.key, false); } }}>
                        <field.Icon size={16} stroke={1.5} /><span>{field.label}</span>
                        {selected.length > 0 && <span className="notification-filter-selection-count">{toggle ? '✓' : selected.length}</span>}
                        {!toggle && <IconChevronRight size={14} stroke={1.5} />}
                    </button>;
                    if (toggle) return <div key={field.key}>{row}</div>;
                    const options = optionsFor(field.key, projects, authors).filter(option => option.label.toLocaleLowerCase().includes(optionSearch.toLocaleLowerCase()));
                    return <Popover.Root key={field.key} open={editing === field.key} onOpenChange={next => { if (!next && escapeFromNested.current) return; onEdit(next ? field.key : 'menu'); }}>
                        <Popover.Anchor asChild>{row}</Popover.Anchor>
                        <Popover.Portal><Popover.Content className="notification-filter-menu notification-filter-submenu" aria-label={`筛选${field.label}`} side="right" align="start" sideOffset={6} collisionPadding={12}
                            onOpenAutoFocus={event => { if (pointerOpening.current) event.preventDefault(); }}
                            onCloseAutoFocus={event => event.preventDefault()}
                            onFocusOutside={event => event.preventDefault()}
                            onPointerDownOutside={event => {
                                const target = event.detail.originalEvent.target;
                                event.preventDefault();
                                if (!nested.current.has('notification-calendar') && !(target instanceof Element && target.closest('.notification-filter-menu'))) onEdit(undefined);
                            }}>
                            {field.key === 'dates' ? <NotificationDateFilter value={value} onApply={onApply} onNested={setNestedOpen} /> : <>
                                <div className="notification-filter-menu-search"><SearchInput aria-label={`搜索${field.label}`} placeholder={`搜索${field.label}…`} value={optionSearch} onChange={event => setOptionSearch(event.currentTarget.value)} onClear={() => setOptionSearch('')} /></div>
                                <div className="notification-filter-options">
                                    {options.length ? options.map(option => <Checkbox key={option.value} size={14} label={option.label} checked={selected.includes(option.value)}
                                        onChange={() => onApply({ ...clearField(field.key), [field.key]: selected.includes(option.value) ? selected.filter(id => id !== option.value) : [...selected, option.value] })} />) : <EmptyState label="暂无数据" />}
                                </div>
                                <div className="notification-filter-menu-footer"><span>可多选，选择后立即生效</span><Button type="text" size="xs" radius={99} disabled={!selected.length} onClick={() => onApply(clearField(field.key))}>清除</Button></div>
                            </>}
                        </Popover.Content></Popover.Portal>
                    </Popover.Root>;
                })}
                {!fields.some(field => field.label.includes(search.trim())) && <EmptyState label="暂无数据" />}
            </div>
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}

function NotificationDateFilter({ value, onApply, onNested }: Pick<Props, 'value' | 'onApply'> & { onNested: (id: string, open: boolean, close?: () => void) => void }) {
    const picker = useRef<ElementRef<typeof ManagementDateRangePicker>>(null);
    useEffect(() => () => onNested('notification-calendar', false), [onNested]);
    const [dates, setDates] = useState<[Date | null, Date | null]>([value.startAt ? new Date(value.startAt) : null, value.endAt ? new Date(value.endAt - 1) : null]);
    const applyDates = (range: [Date | null, Date | null]) => {
        setDates(range);
        const [start, end] = range;
        if (start && end) onApply({ startAt: new Date(start.getFullYear(), start.getMonth(), start.getDate()).getTime(), endAt: new Date(end.getFullYear(), end.getMonth(), end.getDate() + 1).getTime() });
        else if (!start && !end) onApply({ startAt: undefined, endAt: undefined });
    };
    return <div className="notification-filter-dates">
        <span className="notification-filter-hint">按会话最新消息时间筛选</span>
        {[{ days: 1, label: '今天' }, { days: 7, label: '最近 7 天' }, { days: 30, label: '最近 30 天' }].map(option => <button type="button" className="notification-filter-menu-item" key={option.days} onClick={() => {
            const end = new Date(); const start = new Date(end.getFullYear(), end.getMonth(), end.getDate() - option.days + 1); applyDates([start, end]);
        }}><IconCalendar size={15} stroke={1.5} /><span>{option.label}</span></button>)}
        <div className="notification-filter-custom-dates"><span>自定义范围</span>
            <ManagementDateRangePicker ref={picker} value={dates} size="sm" h="28px" fz="13px" fw={400} withinPortal zIndex={1600} placeholder="开始日期" endTimePlaceholder="结束日期"
                onDropdownOpen={() => onNested('notification-calendar', true, () => picker.current?.closeDropdown())}
                onDropdownClose={() => onNested('notification-calendar', false)} onChange={range => applyDates(range ?? [null, null])} />
        </div>
        {Boolean(dates[0]) !== Boolean(dates[1]) && <span className="notification-filter-hint" role="status">请选择完整的开始和结束日期</span>}
        <Button type="text" size="xs" radius={99} onClick={() => applyDates([null, null])}>清除时间范围</Button>
    </div>;
}

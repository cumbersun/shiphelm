import { useState, type ReactNode } from 'react';
import { Avatar } from '@gate/gate-ui';
import { useDebounce } from 'ahooks';
import * as Popover from '@radix-ui/react-popover';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { EmptyState } from '@/ui/EmptyState';
import { SearchInput } from '@/ui/SearchInput';
import { Tag } from '@/ui/Tag';
import type { BoardCard, BoardAssignee } from '@/api/workbenchApi';
import { useUsersQuery, type LifecycleUser } from '@/api/requirementApi';
import { formatSchedule } from './boardModel';
import { bugDiscoveryPhaseLabel } from './workbenchBugPresentation';
import { aiReview, canSchedule, datesOf, deadlineOnly, editable, itemNumber, saveDates, type SaveSchedule } from './workbenchViewModel';

export function ItemRank({ card }: { card: BoardCard }) {
    const rank = card.recommendationRank;
    return rank != null && rank >= 1 && rank <= 10
        ? <span className="wbv-rank" aria-label={`推荐处理顺序 ${rank}`} title={`推荐处理顺序 ${rank}`}>#{rank}</span> : null;
}

export function ItemNumber({ card }: { card: BoardCard }) {
    const number = itemNumber(card);
    return <>{number && <span className="wbv-number" aria-label={`工作项编号 ${number}`} title={`工作项编号 ${number}`}>{number}</span>}
        <ItemRank card={card} /></>;
}

export function ItemType({ card }: { card: BoardCard }) {
    const bug = card.kind === 'bug';
    const label = bug ? '缺陷 · ' + bugDiscoveryPhaseLabel(card.bug?.discoveryPhase) : card.source === 'independent' ? '临时任务' : '任务';
    return <span className="wbv-type" data-bug={bug || undefined} role="img" aria-label={label} title={label}>{bug ? <SidebarMenuItemIcon itemKey="/project-space/bugs" fallback={null} /> : <RequirementDocumentIcon />}</span>;
}

export function FieldPopover({ trigger, label, render }: {
    trigger: ReactNode; label: string; render: (close: () => void) => ReactNode;
}) {
    const [open, setOpen] = useState(false);
    return <Popover.Root open={open} onOpenChange={setOpen}>
        <Popover.Trigger asChild>{trigger}</Popover.Trigger>
        <Popover.Portal><Popover.Content className="wbv-pop" align="end" sideOffset={6} collisionPadding={8} aria-label={label}>
            {render(() => setOpen(false))}
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}

function ScheduleForm({ card, save, close }: { card: BoardCard; save: SaveSchedule; close: () => void }) {
    const [draft, setDraft] = useState(() => datesOf(card));
    const [pending, setPending] = useState(false);
    const [failed, setFailed] = useState(false);
    const invalid = !!draft.start && !!draft.end && draft.start > draft.end;
    return <form className="wbv-form" onSubmit={async e => {
        e.preventDefault();
        if (invalid || pending) return;
        setPending(true); setFailed(false);
        try { await saveDates(save, card, draft); close(); } catch { setPending(false); setFailed(true); }
    }}>
        <span>编辑排期</span>
        {!deadlineOnly(card) && <label>开始日期<input type="date" value={draft.start} onChange={e => setDraft({ ...draft, start: e.target.value })} /></label>}
        <label>{deadlineOnly(card) ? '完成日期' : '结束日期'}<input type="date" value={draft.end} min={draft.start || undefined}
            onChange={e => setDraft({ ...draft, end: e.target.value })} /></label>
        {failed && <small role="alert">排期保存失败，请重试</small>}
        {invalid && <small role="alert">结束日期须晚于或等于开始日期</small>}
        <div className="wbv-form-actions"><button type="button" onClick={() => setDraft({ start: '', end: '' })}>清除排期</button>
            <button type="submit" disabled={pending || invalid}>保存</button></div>
    </form>;
}

export function ScheduleField({ card, save, disabled }: { card: BoardCard; save: SaveSchedule; disabled?: boolean }) {
    const label = card.kind === 'bug' ? bugDiscoveryPhaseLabel(card.bug?.discoveryPhase) : aiReview(card) ? '无需排期'
        : formatSchedule(card.scheduleStart, card.scheduleEnd, deadlineOnly(card) ? 'operation' : undefined).replace('设置排期', '未排期');
    if (card.kind === 'bug') return <span className="wbv-schedule-readonly" title={'发现阶段：' + label}><Tag variant="status" tone="muted" className="wbv-phase-tag">{label}</Tag></span>;
    if (!canSchedule(card)) return <span className="wbv-clip wbv-schedule-readonly" title={label}>{label}</span>;
    return <FieldPopover label="编辑排期" trigger={<button className="wbv-cell wbv-schedule-edit" disabled={disabled} aria-label={`编辑排期：${card.title}`}>{label}</button>}
        render={close => <ScheduleForm card={card} save={save} close={close} />} />;
}

export type SaveAssignees = (card: BoardCard, value: BoardAssignee | BoardAssignee[]) => Promise<unknown>;

function OwnerPicker({ card, users, save, close }: { card: BoardCard; users: LifecycleUser[]; save: SaveAssignees; close: () => void }) {
    const [query, setQuery] = useState('');
    const keyword = useDebounce(query.trim(), { wait: 250 });
    const remote = useUsersQuery({ status: 'ACTIVE', keyword, page: 1, pageSize: 20 }, { enabled: !!keyword });
    const current = card.assignees ?? [card.assignee];
    const multiple = card.kind === 'bug';
    const [selected, setSelected] = useState<BoardAssignee[]>(() => (multiple ? card.assigneeUserIds ?? current.map(u => u.id) : [card.assignee.id])
        .filter(Boolean).map(id => current.find(u => u.id === id) ?? { id, name: users.find(u => u.id === id)?.username || id }));
    const [saving, setSaving] = useState(false);
    const [failed, setFailed] = useState(false);
    const shown = (query.trim() ? (keyword === query.trim() ? remote.data?.list : []) : users) ?? [];
    const options = new Map((query.trim() ? [] : selected).map(u => [u.id, u]));
    for (const u of shown) options.set(u.id, { id: u.id, name: u.username, avatarUrl: u.avatarUrl || undefined });
    async function submit(value: BoardAssignee | BoardAssignee[]) {
        setSaving(true); setFailed(false);
        try { await save(card, value); close(); } catch { setSaving(false); setFailed(true); }
    }
    return <div className="wbv-form"><SearchInput value={query} placeholder="搜索负责人" onChange={e => setQuery(e.currentTarget.value)} />
        <div className="wbv-options">{[...options.values()].map(u => {
            const checked = selected.some(s => s.id === u.id);
            return <button key={u.id} type="button" disabled={saving} aria-pressed={checked} onClick={() => {
                if (!multiple) void submit(u);
                else setSelected(checked ? selected.filter(v => v.id !== u.id) : [...selected, u]);
            }}><span className="wbv-owners">
                <Avatar src={u.avatarUrl} name={u.name} alt="" size={20} rounded className="shrink-0" />
                <span className="wbv-clip" title={u.name}>{u.name}</span>
            </span>{checked && <span>✓</span>}</button>;
        })}{!options.size && <EmptyState variant="compact" label={remote.isFetching ? '正在搜索…' : '暂无匹配人员'} />}</div>
        {failed && <small role="alert">负责人保存失败，请重试</small>}
        {multiple && <button className="wbv-control" disabled={saving || !selected.length} onClick={() => void submit(selected)}>保存</button>}
    </div>;
}

export function OwnerField({ card, users, save, disabled }: { card: BoardCard; users: LifecycleUser[]; save: SaveAssignees; disabled?: boolean }) {
    const owners = card.assignees ?? [card.assignee];
    const names = owners.map(u => u.name).filter(Boolean).join('、') || '暂无执行人';
    const content = <span className="wbv-owners">{owners[0]?.name && <Avatar src={owners[0].avatarUrl} name={owners[0].name} alt="" size={18} rounded />}<span className="wbv-clip">{names}</span></span>;
    if (!editable(card)) return <span className="wbv-clip" title={names}>{content}</span>;
    return <FieldPopover label="编辑负责人" trigger={<button className="wbv-cell" disabled={disabled} aria-label={`编辑负责人：${card.title}`} title={names}>{content}</button>}
        render={close => <OwnerPicker {...{ card, users, save, close }} />} />;
}

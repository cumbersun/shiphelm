import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Avatar, Tooltip } from '@gate/gate-ui';
import * as Popover from '@radix-ui/react-popover';
import type { AvatarStackItem } from '@/ui/AvatarStack';
import { PropertyMembersList } from '@/ui/PropertyMembersList';
import { IconX } from '@/ui/icons';
import { RequirementUserPlaceholderIcon } from '@/views/requirement-lifecycle/RequirementUserPlaceholderIcon';
import './RequirementMultiValueCell.css';
import './RequirementToolbarSummary.css';
import './RequirementPeopleCell.css';

export type ListPeopleCellProps = {
    items: AvatarStackItem[];
    roleKey: string;
    detailLabel?: string;
    readOnly?: boolean;
    emptyText?: string;
};

/** Shared people presentation; read-only names never imply property editing. */
export function ListPeopleCell({ items, roleKey, detailLabel, readOnly = true, emptyText = '-' }: ListPeopleCellProps) {
    const users = items.filter((item, index) => items.findIndex(other => other.id === item.id) === index);
    const roleLabel = roleKey === 'PM' ? 'PMO' : roleKey === 'DEV' ? 'Dev' : roleKey === 'actual_proposer' ? '实际提出人' : roleKey === 'requirement_creator' ? '创建人' : roleKey;
    const emptyLabel = roleKey === 'actual_proposer' ? '未填写' : roleKey === 'requirement_creator' ? '未记录' : '未分配';
    const first = users[0];
    const text = useRef<HTMLSpanElement>(null);
    const [overflow, setOverflow] = useState(false);
    const [hint, setHint] = useState(false);
    const [open, setOpen] = useState(false);
    const openMode = useRef<'hover' | 'click'>('click');
    const enterTimer = useRef<ReturnType<typeof setTimeout>>();
    const leaveTimer = useRef<ReturnType<typeof setTimeout>>();
    const closeButton = useRef<HTMLButtonElement>(null);
    const clearTimers = () => {
        clearTimeout(enterTimer.current);
        clearTimeout(leaveTimer.current);
    };
    useEffect(() => clearTimers, []);
    const enterMembers = () => {
        clearTimers();
        if (users.length <= 1 || open) return;
        enterTimer.current = setTimeout(() => {
            openMode.current = 'hover';
            setHint(false);
            setOpen(true);
        }, 180);
    };
    const leaveMembers = () => {
        clearTimers();
        if (openMode.current === 'hover') {
            leaveTimer.current = setTimeout(() => setOpen(false), 160);
        }
    };
    useLayoutEffect(() => {
        if (!text.current) return;
        const measure = () => setOverflow(Boolean(text.current && text.current.scrollWidth > text.current.clientWidth + 1));
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(text.current);
        return () => observer.disconnect();
    }, [first?.name]);
    const Trigger = readOnly ? 'span' : 'button';
    return <span className="requirement-people-cell" onMouseEnter={enterMembers} onMouseLeave={leaveMembers}>
        <Tooltip label={first?.name} disabled={!first || !overflow} opened={Boolean(first) && hint && overflow && !open}
            events={{ hover: false, focus: false }} position="bottom-start" multiline withinPortal zIndex={1400}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}>
            <Trigger type={readOnly ? undefined : "button"} tabIndex={readOnly ? (overflow ? 0 : undefined) : undefined} data-requirement-person-role={readOnly ? undefined : roleKey}
                aria-label={readOnly ? undefined : detailLabel ? `${detailLabel}：${first?.name ?? emptyLabel}` : `查看需求详情并定位 ${roleLabel}：${first?.name ?? emptyLabel}`}
                className={`requirement-people-detail${readOnly ? ' list-people-readonly' : ''}`}
                onMouseEnter={() => setHint(users.length <= 1)} onMouseLeave={() => setHint(false)}
                onFocus={() => setHint(true)} onBlur={() => setHint(false)}
                onClick={() => { clearTimers(); setOpen(false); setHint(false); }}
                onKeyDown={event => {
                    if (event.key === 'Escape' && hint && overflow) {
                        event.preventDefault(); event.stopPropagation(); setHint(false);
                    }
                }}>
                {first && <span className="requirement-people-avatars" aria-hidden>
                    {users.slice(0, 3).map(user => <span key={user.id} className="requirement-people-avatar">
                        <Avatar src={user.avatarUrl || undefined} name={user.name} size={20} rounded autoContrast alt="">{!user.avatarUrl ? user.name.slice(0, 1) : null}</Avatar>
                    </span>)}
                </span>}
                <span ref={text} className={`requirement-people-name${first || readOnly ? '' : ' requirement-people-empty'}`}>{first ? first.name : readOnly ? emptyText : <RequirementUserPlaceholderIcon size={16} />}</span>
            </Trigger>
        </Tooltip>
        {users.length > 1 && <Popover.Root open={open} onOpenChange={next => { clearTimers(); if (next) openMode.current = 'click'; setOpen(next); setHint(false); }}>
            <Popover.Trigger asChild><button type="button" className="requirement-people-more"
                aria-label={`查看全部 ${roleLabel} 成员，共 ${users.length} 人`}
                onClick={event => {
                    event.stopPropagation();
                    clearTimers();
                    if (open && openMode.current === 'hover') {
                        event.preventDefault();
                        openMode.current = 'click';
                        closeButton.current?.focus();
                    }
                }} onAuxClick={event => event.stopPropagation()}>+{users.length - 1}</button></Popover.Trigger>
            <Popover.Portal><Popover.Content className="requirement-multi-popup requirement-people-popup" side="bottom" align="end" sideOffset={6} collisionPadding={16}
                aria-label={`${roleLabel} 成员`}
                onMouseEnter={clearTimers} onMouseLeave={leaveMembers}
                onOpenAutoFocus={event => { if (openMode.current === 'hover') event.preventDefault(); }}
                onCloseAutoFocus={event => { if (openMode.current === 'hover') event.preventDefault(); }}
                onFocusCapture={() => { clearTimers(); openMode.current = 'click'; }}
                onClick={event => event.stopPropagation()} onAuxClick={event => event.stopPropagation()}
                onEscapeKeyDown={event => event.stopPropagation()}>
                <div className="requirement-multi-heading"><span>{roleLabel} · 共 {users.length} 人</span><Popover.Close asChild><button ref={closeButton} type="button" aria-label="关闭成员名单" className="requirement-multi-close"><IconX size={14} stroke={1.5} aria-hidden /></button></Popover.Close></div>
                <PropertyMembersList label={`全部 ${roleLabel} 成员`} users={users.map(user => ({ userId: user.id, label: user.name, avatarUrl: user.avatarUrl }))} />
            </Popover.Content></Popover.Portal>
        </Popover.Root>}
    </span>;
}

/** A single read-only identity; display-only fallback keys never become user IDs or actions. */
export function ListPersonCell({ name, avatarUrl, emptyText = '-' }: { name?: string; avatarUrl?: string | null; emptyText?: string }) {
    return <ListPeopleCell roleKey="人员" emptyText={emptyText} items={name && name !== '-' ? [{ id: 'display-only', name, avatarUrl }] : []} />;
}

import type { ReactNode } from 'react';
import { Avatar } from '@gate/gate-ui';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { FeedbackDetailInlineField } from './FeedbackDetailInlineField';
import { PopupMenu } from '@/ui/PopupMenu';
import { IconDots } from '@/ui/icons';
import { FEEDBACK_STAGE_LABELS } from './feedbackModules';
import type { FeedbackParticipantField, FeedbackParticipantRole } from './feedbackParticipants';
import styles from './FeedbackDetail.module.css';

export function FeedbackNodeOperations({ detail, stage, disabled, assignee, onRollback, children }: {
    detail: FeedbackDetail; stage: FeedbackDetail['stage']; disabled: boolean;
    assignee?: { role: FeedbackParticipantRole; field: FeedbackParticipantField };
    onRollback?: () => void;
    children: ReactNode;
}) {
    const users = useAllUsersQuery({ status: 'ACTIVE', spaceId: detail.spaceId });
    const historical = stage !== detail.stage;
    const options = new Map(detail.participants.map(person => [person.userId, { value: person.userId, label: person.name || person.userId, avatarUrl: person.avatarUrl }]));
    for (const user of users.data ?? []) {
        options.set(user.id, { value: user.id, label: user.username || user.id, avatarUrl: user.avatarUrl || options.get(user.id)?.avatarUrl });
    }
    const assignees = (assignee?.field.displayedUserIds ?? assignee?.field.value ?? []).map(id => options.get(id) ?? { value: id, label: id, avatarUrl: null });
    const rollback = historical ? undefined : onRollback;
    return <section aria-label="节点人员与操作" className={styles.nodeOperations}>
        <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="text-sm font-medium">{FEEDBACK_STAGE_LABELS[stage]}</span>
            {children || rollback ? <div role="group" aria-label="节点操作" className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
                {children}
                {rollback ? <PopupMenu>
                    <PopupMenu.Trigger><button type="button" aria-label="节点更多操作" disabled={disabled} className="flex size-6 items-center justify-center rounded border-0 bg-transparent"><IconDots size={16} /></button></PopupMenu.Trigger>
                    <PopupMenu.Content menu={[{ key: 'rollback', label: '回滚节点', onClick: rollback }]} />
                </PopupMenu> : null}
            </div> : null}
        </div>
        {assignee ? <div className="flex min-w-0 flex-wrap items-center gap-3">
            <div className="w-48 min-w-0 max-w-full"><FeedbackDetailInlineField {...assignee.field} key={stage} label={stage === 'pending_acceptance' ? `${assignee.role}受理人` : `${assignee.role}负责人`} ariaLabel="节点负责人" hideLabel multiple users
                options={[...options.values()]}
                display={<div className="flex min-w-0 items-center gap-2 overflow-hidden text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                    {assignees.length ? assignees.map(({ value, label, avatarUrl }) => (
                        <div key={value} className="flex min-w-0 items-center gap-1 overflow-hidden">
                            <Avatar size={16} rounded src={avatarUrl || null} alt="" aria-hidden="true" className="shrink-0" />
                            <span className="truncate">{label}</span>
                        </div>
                    )) : '未分配'}
                </div>}
                disabled={assignee.field.disabled || historical || users.isPending || users.isError} /></div>
        </div> : null}
    </section>;
}

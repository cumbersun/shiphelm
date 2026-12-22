import { Tooltip } from '@gate/gate-ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { ParticipantAvatarStack, ParticipantMembersTooltip } from '../requirement-lifecycle/ParticipantMembersPresentation';
import type { WorkItem } from '@/types/requirementWorkflow';
import { parseWorkItemScheduleDate } from '../requirement-lifecycle/workItemScheduleDate';

export function WorkflowTaskMetadata({ workItem }: { workItem: WorkItem }) {
    const start = parseWorkItemScheduleDate(workItem.plannedStartAt)?.format('MM/DD');
    const end = parseWorkItemScheduleDate(workItem.plannedEndAt)?.format('MM/DD');
    const estimate = workItem.estimateDays == null || String(workItem.estimateDays).trim() === '' ? null : Number(workItem.estimateDays);
    const hasEstimate = estimate !== null && Number.isFinite(estimate) && estimate >= 0;
    const member = workItem.assigneeName?.trim() || '';
    const avatar = workItem.assigneeAvatarUrl?.trim() || '';
    const users = member ? [{ userId: workItem.assigneeUserId || workItem.assigneeUserKey || member, label: member, avatarUrl: avatar || undefined }] : [];
    const groupClass = 'flex min-w-0 max-w-full items-center gap-2';
    const valueClass = 'm-0 font-medium text-text-text-primary';
    return <dl className="m-0 flex flex-wrap items-center justify-end gap-x-6 gap-y-2 px-4 py-3 text-xs" aria-label="任务估时、排期与成员">
        <div className={groupClass}>
            <dt className="sr-only">估时</dt>
            <dd className={hasEstimate ? valueClass : 'm-0 text-text-text-tertiary'}><Tooltip label="估时" withinPortal zIndex={APP_OVERLAY_Z_INDEX.globalNavigation} events={{ hover: true, focus: true, touch: false }}><span tabIndex={0}>{hasEstimate ? `${estimate} 人天` : '未估时'}</span></Tooltip></dd>
        </div>
        <div className={groupClass}>
            <dt className="sr-only">排期</dt>
            <dd className={`${start || end ? valueClass : 'm-0 text-text-text-tertiary'} whitespace-nowrap tabular-nums`}><Tooltip label="排期" withinPortal zIndex={APP_OVERLAY_Z_INDEX.globalNavigation} events={{ hover: true, focus: true, touch: false }}><span tabIndex={0}>{[start, end].filter(Boolean).join('–') || '未排期'}</span></Tooltip></dd>
        </div>
        <div className={groupClass}>
            <dt className="sr-only">成员</dt>
            <dd className={`m-0 flex min-w-0 items-center gap-2 ${member ? 'font-medium text-text-text-primary' : 'text-text-text-tertiary'}`}>
                {member ? <ParticipantMembersTooltip users={users}>
                    <span tabIndex={0} aria-label={member} className="inline-flex rounded-full">
                        <ParticipantAvatarStack users={users} size={24} />
                    </span>
                </ParticipantMembersTooltip> : <span>未分配</span>}
            </dd>
        </div>

    </dl>;
}

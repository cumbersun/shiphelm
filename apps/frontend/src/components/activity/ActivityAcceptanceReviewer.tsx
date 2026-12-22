import type { ActivityTimelineItem } from '@/api/activityApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { SystemEventValueChip } from './activitySystemEventShared';

function AcceptanceReviewer({ id, name }: { id: string; name: string }) {
    const { data: users } = useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
    const user = users?.find(user => user.id === id || user.userId === id);
    return <span className="inline-flex align-middle"><SystemEventValueChip value={{ type: 'user', display: name, user: { id, name, avatarUrl: user?.avatarUrl } }} /></span>;
}

/** Preserve the event's historical reviewer identity; reuse the directory only for the avatar. */
export function ActivityAcceptanceReviewer({ item, text }: { item: ActivityTimelineItem; text: string }) {
    const rawTarget = item.detailTarget ?? item.detail?.detailTarget;
    const target = rawTarget && typeof rawTarget === 'object' ? rawTarget as Record<string, unknown> : undefined;
    const id = typeof target?.reviewerId === 'string' ? target.reviewerId : '';
    const name = typeof target?.reviewerName === 'string' ? target.reviewerName : '';
    const suffix = `（经办人 ${name}）`;
    if (item.eventType !== 'product_acceptance.task_created' || !id || !name || !text.endsWith(suffix)) {
        return <>{text}</>;
    }
    return <>{text.slice(0, -suffix.length)}{' 经办人为 '}<AcceptanceReviewer id={id} name={name} /></>;
}

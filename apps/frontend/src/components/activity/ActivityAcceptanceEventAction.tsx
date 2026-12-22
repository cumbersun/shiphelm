import type { ActivityTimelineItem } from '@/api/activityApi';
import { ActivityAcceptanceReviewer } from './ActivityAcceptanceReviewer';
import { resolveActivityRelationTarget } from './activityRelationLink';

export function isProductAcceptanceEvent(item: ActivityTimelineItem) {
    return ['product_acceptance.task_created', 'product_acceptance.result_confirmed', 'product_acceptance.result_changed', 'product_acceptance.task_completed'].includes(item.eventType ?? '');
}

/** Requirement events link to the review task; its own timeline omits that reference. */
export function ActivityAcceptanceEventAction({ item, verb, showTaskReference = true }: { item: ActivityTimelineItem; verb: string; showTaskReference?: boolean }) {
    if (!showTaskReference) {
        let text = verb;
        if (item.eventType === 'product_acceptance.task_created') {
            const reviewerStart = verb.lastIndexOf('（经办人 ');
            text = '创建了产品验收复核任务' + (reviewerStart >= 0 ? verb.slice(reviewerStart) : '');
        } else if (item.eventType === 'product_acceptance.task_completed') {
            text = '产品验收复核任务已完成';
        } else {
            const referenceStart = verb.lastIndexOf('（任务 ');
            if (referenceStart >= 0 && verb.endsWith('）')) text = verb.slice(0, referenceStart);
        }
        return <ActivityAcceptanceReviewer item={item} text={text} />;
    }
    const target = resolveActivityRelationTarget(item);
    const raw = item.detailTarget ?? item.detail?.detailTarget;
    const detail = raw && typeof raw === 'object' ? raw as Record<string, unknown> : undefined;
    const title = typeof detail?.title === 'string' ? detail.title.trim() : '';
    const missionNo = target?.missionNo;
    if (target?.objectType !== 'mission' || !missionNo) return <ActivityAcceptanceReviewer item={item} text={verb} />;
    const index = verb.lastIndexOf(missionNo);
    if (index < 0) return <ActivityAcceptanceReviewer item={item} text={verb} />;
    const label = title ? `${title} · ${missionNo}` : missionNo;
    const titleIndex = verb.lastIndexOf(label);
    const start = titleIndex >= 0 ? titleIndex : index;
    const end = index + missionNo.length;
    return <span>{verb.slice(0, start)}{target.href ? <a href={target.href} target="_blank" rel="noopener noreferrer" className="cursor-pointer text-[var(--color-link-default,var(--app-accent))] no-underline" data-activity-relation-link="true">{label}</a> : label}<ActivityAcceptanceReviewer item={item} text={verb.slice(end)} /></span>;
}

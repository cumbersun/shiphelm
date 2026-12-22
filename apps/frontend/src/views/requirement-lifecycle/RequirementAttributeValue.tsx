import { IconCircleDashed, IconCircleCheck, IconCircleX } from '@/ui/icons';

export const REQUIREMENT_REVIEW_RESULT_LABELS = { unreviewed: '未评审', passed: '评审通过', failed: '评审不通过' };
export type RequirementReviewResultValue = keyof typeof REQUIREMENT_REVIEW_RESULT_LABELS;
const reviewPresentation = {
    unreviewed: { icon: IconCircleDashed, color: 'var(--color-text-text-secondary)' },
    passed: { icon: IconCircleCheck, color: 'var(--color-text-text-success, #249f49)' },
    failed: { icon: IconCircleX, color: 'var(--color-text-text-error, #d92d20)' },
};
export function RequirementReviewResultDisplay({ value }: { value: RequirementReviewResultValue }) {
    const { icon: Icon, color } = reviewPresentation[value];
    return <span className="property-review-value flex min-w-0 items-center gap-1 font-normal text-[var(--detail-property-text)]">
        <Icon size={16} stroke={1.5} aria-hidden className="shrink-0" style={{ color }} />
        <span className="truncate">{REQUIREMENT_REVIEW_RESULT_LABELS[value]}</span>
    </span>;
}

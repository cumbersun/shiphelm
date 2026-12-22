import type { FeedbackStage } from '@/api/feedbackApi';
import { FEEDBACK_STAGES, FEEDBACK_STAGE_LABELS } from './feedbackModules';
import styles from './FeedbackDetail.module.css';

const COMPLETED_STAGE_LABELS: Record<FeedbackStage, string> = {
    pending_acceptance: '已受理', processing: '已处理', pending_confirmation: '已确认', pending_review: '已审核', closed: '已关闭',
};

export function FeedbackStageProgress({ currentStage, isSuspended, isTerminated, selectedStage, onSelect }: {
    currentStage: FeedbackStage; isSuspended: boolean; isTerminated?: boolean; selectedStage?: FeedbackStage; onSelect?: (stage: FeedbackStage) => void;
}) {
    const currentIndex = FEEDBACK_STAGES.indexOf(currentStage);
    return <div role="region" aria-label="反馈处理阶段" className={styles.stageProgress}>
        <ol className={styles.stageList}>
            {FEEDBACK_STAGES.map((stage, index) => {
                const completed = index < currentIndex;
                return <li key={stage} className={styles.stageItem}>
                    <button type="button" onClick={() => onSelect?.(stage)} aria-pressed={(selectedStage ?? currentStage) === stage} className={styles.stageBadge}
                        aria-current={stage === currentStage ? 'step' : undefined}
                        data-completed={completed} data-current={stage === currentStage} data-terminated={isTerminated || undefined}
                        title={completed ? `${FEEDBACK_STAGE_LABELS[stage]}：已完成` : stage === currentStage ? `当前阶段：${FEEDBACK_STAGE_LABELS[stage]}${isSuspended ? '（已挂起）' : ''}` : undefined}>
                        {completed ? <svg aria-hidden className={styles.stageCheck} viewBox="0 0 24 24" fill="none"><path d="m5 12 4 4L19 6" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" /></svg> : <span aria-hidden className={styles.stageDot} />}
                        {completed ? COMPLETED_STAGE_LABELS[stage] : FEEDBACK_STAGE_LABELS[stage]}
                    </button>
                </li>;
            })}
        </ol>
    </div>;
}

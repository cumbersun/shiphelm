import type { FeedbackDetail } from '@/api/feedbackApi';
import { buildFormDraftKey, readFormDraft, saveOrClearFormDraft } from '@/utils/formDraft';
import { feedbackCurrentModule, type FeedbackModuleData } from './feedbackModules';

type NodeDraft = Pick<FeedbackDetail, 'feedbackType' | 'stage' | 'currentStep' | 'cycleNo' | 'nodeAttempt'> & { draft: FeedbackModuleData };
const key = (userId: string, id: string, reference = false) => buildFormDraftKey('feedback-node', [userId, id, reference ? 'reference' : 'current']);
export function sameFeedbackNode(a: Pick<FeedbackDetail, 'currentStep' | 'cycleNo' | 'nodeAttempt'>, b: Pick<FeedbackDetail, 'currentStep' | 'cycleNo' | 'nodeAttempt'>) {
    return a.currentStep === b.currentStep && a.cycleNo === b.cycleNo && a.nodeAttempt === b.nodeAttempt;
}
export function rememberFeedbackNodeDraft(userId: string, detail: FeedbackDetail, draft: FeedbackModuleData | null, reference = false) {
    saveOrClearFormDraft(key(userId, detail.id, reference), draft === null ? null : {
        feedbackType: detail.feedbackType, stage: detail.stage, currentStep: detail.currentStep,
        cycleNo: detail.cycleNo, nodeAttempt: detail.nodeAttempt, draft,
    });
}
export function restoreFeedbackNodeDraft(userId: string, detail: FeedbackDetail) {
    const current = readFormDraft<NodeDraft>(key(userId, detail.id));
    const valid = (value: NodeDraft | null): value is NodeDraft => Boolean(value && value.feedbackType === detail.feedbackType && value.draft && typeof value.draft === 'object' && !Array.isArray(value.draft) && feedbackCurrentModule({ ...detail, currentStep: value.currentStep }));
    const matching = valid(current) && sameFeedbackNode(current, detail) ? current : null;
    const old = valid(current) && !matching ? current : readFormDraft<NodeDraft>(key(userId, detail.id, true));
    const reference = valid(old) ? {
        detail: { ...detail, ...old, nodeData: {}, nodeResults: {}, nodeResultValidity: {}, fieldRules: {}, allowedActions: [] } as FeedbackDetail,
        draft: old.draft,
    } : null;
    if (reference) {
        const module = feedbackCurrentModule(reference.detail)!;
        reference.detail.nodeData = { [module]: old!.draft };
    }
    return { draft: matching?.draft, reference };
}

import type { FeedbackActionInput, FeedbackDetail, FeedbackNodeResult, FeedbackStage, FeedbackStep, SuggestionEvaluation } from '@/api/feedbackApi';

export type FeedbackModuleKey = 'suggestionEvaluation' | 'issueEvaluation' | 'issueProcessing' | 'confirmation' | 'review';
export type FeedbackModuleData = Record<string, unknown>;
export type FeedbackModuleView = {
    key: FeedbackModuleKey; title: string; source: 'draft' | 'formal'; data: FeedbackModuleData;
    valid: boolean; submittedBy?: string; submittedAt?: string; submissionId?: string;
};

const MODULE_TITLES: Record<FeedbackModuleKey, string> = {
    suggestionEvaluation: '建议评估', issueEvaluation: 'QC 评估', issueProcessing: '问题处理', confirmation: 'TS 确认', review: 'TS Check 审核',
};
export const FEEDBACK_STAGE_LABELS: Record<FeedbackStage, string> = {
    pending_acceptance: '待受理', processing: '受理中', pending_confirmation: '确认中', pending_review: '审核中', closed: '已关闭',
};
export const FEEDBACK_STAGES: FeedbackStage[] = ['pending_acceptance', 'processing', 'pending_confirmation', 'pending_review', 'closed'];
export function feedbackStageAssigneeRole(kind: FeedbackDetail['feedbackType'], stage: FeedbackStage): 'PD' | 'QC' | 'TS' | 'TSCheck' | undefined {
    if (stage === 'pending_acceptance' || stage === 'processing') return kind === 'suggestion' ? 'PD' : 'QC';
    if (stage === 'pending_confirmation') return 'TS';
    if (stage === 'pending_review') return 'TSCheck';
    return undefined;
}
const MODULE_STAGES: Record<FeedbackModuleKey, FeedbackStage> = {
    suggestionEvaluation: 'processing', issueEvaluation: 'processing', issueProcessing: 'processing', confirmation: 'pending_confirmation', review: 'pending_review',
};
export function feedbackCurrentModule(detail: FeedbackDetail): FeedbackModuleKey | null {
    const modules: Partial<Record<FeedbackStep, FeedbackModuleKey>> = { suggestion_evaluation: 'suggestionEvaluation', issue_evaluation: 'issueEvaluation', issue_processing: 'issueEvaluation', ts_confirmation: 'confirmation', ts_review: 'review' };
    return modules[detail.currentStep] ?? null;
}

/** Reopened modules show only their current form; earlier completed modules remain cumulative. */
export function feedbackModuleViews(detail: FeedbackDetail, viewStage?: FeedbackStage): FeedbackModuleView[] {
    const keys: FeedbackModuleKey[] = detail.feedbackType === 'suggestion'
        ? ['suggestionEvaluation', 'confirmation', 'review'] : ['issueEvaluation', 'issueProcessing', 'confirmation', 'review'];
    const current = feedbackCurrentModule(detail);
    const drafts = detail.nodeData as Partial<Record<FeedbackModuleKey, FeedbackModuleData>>;
    const results = detail.nodeResults as Partial<Record<FeedbackModuleKey, FeedbackNodeResult<FeedbackModuleData>>>;
    const validity = detail.nodeResultValidity as Partial<Record<FeedbackModuleKey, { valid: boolean }>>;
    return keys.flatMap((key): FeedbackModuleView[] => {
        if (viewStage) {
            if (MODULE_STAGES[key] !== viewStage || key === 'issueProcessing' && !results[key]) return [];
            const result = results[key];
            return result && key !== current ? [{ key, title: MODULE_TITLES[key], source: 'formal', data: result.data, valid: validity[key]?.valid === true, submittedBy: result.submittedBy, submittedAt: result.submittedAt, submissionId: result.submissionId }]
                : [{ key, title: MODULE_TITLES[key], source: 'draft', data: key === current ? drafts[key] ?? {} : {}, valid: false }];
        }

        if (FEEDBACK_STAGES.indexOf(MODULE_STAGES[key]) > FEEDBACK_STAGES.indexOf(detail.stage)) return [];
        const views: FeedbackModuleView[] = [];
        const result = results[key];
        if (result && key !== current && !(key === 'issueProcessing' && current === 'issueEvaluation')) views.push({ key, title: MODULE_TITLES[key], source: 'formal', data: result.data, valid: validity[key]?.valid === true,
            submittedBy: result.submittedBy, submittedAt: result.submittedAt, submissionId: result.submissionId });
        if (key === current) views.push({ key, title: MODULE_TITLES[key], source: 'draft', data: drafts[key] ?? (key === 'issueEvaluation' && detail.currentStep === 'issue_processing' ? results.issueEvaluation?.data ?? {} : {}), valid: false });
        return views;
    });
}

export function feedbackSuggestionPayload(value: SuggestionEvaluation): SuggestionEvaluation {
    return ['无效建议', '无法判断'].includes(value.conclusion ?? '') ? { conclusion: value.conclusion, reply: value.reply } : { ...value };
}

export function feedbackActionsForDraft(detail: FeedbackDetail, data: FeedbackModuleData) {
    if (detail.stage === 'closed') return [];
    return detail.allowedActions.filter((item) => !['escalate', 'reopen'].includes(item.code))
        .filter(item => !detail.isTerminated || item.code === 'restart')
        .filter(item => item.code !== 'suspend' || !detail.isSuspended && detail.stage === 'processing' && (detail.feedbackType === 'suggestion'
            ? detail.currentStep === 'suggestion_evaluation' && ['无法判断', '有效建议'].includes(String(data.conclusion))
            : ['issue_evaluation', 'issue_processing'].includes(detail.currentStep)));
}

/** The server determines destinations; the UI posts only the action, version and its module. */
export function feedbackActionInput(detail: FeedbackDetail, action: string, data: FeedbackModuleData, suspendReason = '', nextFollowUpAt = ''): FeedbackActionInput {
    if (!feedbackActionsForDraft(detail, data).some((item) => item.code === action)) throw new Error('当前节点不支持该操作');
    const expectedVersion = detail.version;
    switch (action) {
        case 'accept': case 'resume': case 'terminate': case 'restart': case 'rollback_node':
            return { action, expectedVersion };
        case 'submit_issue_evaluation':
            return { action, expectedVersion, fields: { issueEvaluation: data } };
        case 'submit_processing':
            return detail.feedbackType === 'suggestion'
                ? { action, expectedVersion, fields: { suggestionEvaluation: feedbackSuggestionPayload(data) } }
                : { action, expectedVersion, fields: { issueProcessing: data } };
        case 'confirm_pass':
            return { action, expectedVersion, fields: { confirmation: { completed: typeof data.completed === 'boolean' ? data.completed : undefined, comment: typeof data.comment === 'string' ? data.comment : undefined } } };
        case 'return_processing':
            return { action, expectedVersion, fields: { confirmation: { completed: typeof data.completed === 'boolean' ? data.completed : undefined, comment: typeof data.comment === 'string' ? data.comment : undefined } } };
        case 'close': case 'return_confirmation':
            return { action, expectedVersion, fields: { review: data } };
        case 'suspend':
            return { action, expectedVersion, fields: { suspendReason, nextFollowUpAt, ...(detail.feedbackType === 'suggestion' ? { suggestionEvaluation: feedbackSuggestionPayload(data) } : { issueEvaluation: data }) } };
        default:
            throw new Error('未知反馈操作');
    }
}

export function feedbackDefaultModuleData(detail: FeedbackDetail, data: FeedbackModuleData): FeedbackModuleData {
    const module = feedbackCurrentModule(detail);
    if (module === 'confirmation') return { ...data, completed: typeof data.completed === 'boolean' ? data.completed : true };
    if (module !== 'review') return data;
    const result = { ...data };
    for (const key of detail.feedbackType === 'suggestion' ? ['timeliness', 'accuracy', 'resolutionRate'] : ['timeliness', 'analysis', 'accuracy', 'reasonableness']) {
        if (detail.feedbackType === 'suggestion') result[key] = data[key] || '检查通过';
        else { const dimension = data[key] as Record<string, unknown> | undefined; result[key] = { ...dimension, result: dimension?.result || '检查通过' }; }
    }
    if (detail.feedbackType === 'issue') result.productSuggestion = data.productSuggestion || '无';
    return result;
}
export function feedbackNeedsAssociation(kind: FeedbackDetail['feedbackType'], data: FeedbackModuleData): boolean {
    return kind === 'suggestion' ? data.conclusion === '有效建议' && ['功能优化', '交互优化', '文案优化', '新增功能'].includes(String(data.suggestionType)) : data.engineeringConclusion === '确认 Bug';
}
export function feedbackShowsAssociation(detail: FeedbackDetail, data: FeedbackModuleData): boolean {
    return feedbackNeedsAssociation(detail.feedbackType, data) || (detail.feedbackType === 'suggestion'
        && detail.currentStep === 'suggestion_evaluation' && data.conclusion === '有效建议' && !data.suggestionType);
}
export function feedbackCleanAssessment(kind: FeedbackDetail['feedbackType'], data: FeedbackModuleData): FeedbackModuleData {
    if (kind === 'suggestion' && ['无效建议', '无法判断'].includes(String(data.conclusion))) return { conclusion: data.conclusion, reply: data.reply };
    if (kind === 'issue' && ['非 Bug', '无法判断'].includes(String(data.engineeringConclusion))) { const next = { ...data }; delete next.issueType; return next; }
    return data;
}

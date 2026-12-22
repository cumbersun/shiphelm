/** Bug 推进接口契约；规则和执行人资格由 Backend 判断。 */
export interface BugProgressActivity {
    resultId?: string;
    resultType: string;
    urgency: string;
    nextHandlerUserIds: string[];
    actionRequired: boolean;
    actionCode: string;
    actionText: string;
    actionParams: {
        verifyRelease?: boolean;
        recordVerifiedVersion?: boolean;
        reopenOnFailure?: boolean;
    };
    reasonText: string;
    sources: Record<string, string>;
    evaluatedAt: string;
    feedback?: 'AGREE' | 'DISAGREE' | null;
}

export interface BoardBugProgress extends BugProgressActivity {
    calculationState: 'VALID' | 'UPDATING' | 'DATA_ERROR' | 'REMOVED' | string;
    deadlineAt?: string;
    nextEvaluationAt?: string;
    sourceRevision: number;
    abeeProjectionStatus: string;
    abeeCommentId?: string;
    abeeLocatable: boolean;
}

import type { BoardBugProgress } from '@/api/bugProgressTypes';

export const bugProgressFixture: BoardBugProgress = {
    resultId: 'bug-result', resultType: 'ACTION_REQUIRED', urgency: 'RED', actionRequired: true,
    nextHandlerUserIds: ['user-me', 'user-2'], actionCode: 'VERIFY_BUG', actionText: '立即回归验证',
    actionParams: { verifyRelease: true, recordVerifiedVersion: true, reopenOnFailure: true },
    reasonText: '线上 P1 已超过处理时限', sources: { status: 'resolved', priority: 'P1' },
    evaluatedAt: '2026-10-22T04:00:00Z', calculationState: 'VALID', sourceRevision: 2,
    abeeProjectionStatus: 'CREATED', abeeCommentId: 'bug-abee-comment', abeeLocatable: true,
};

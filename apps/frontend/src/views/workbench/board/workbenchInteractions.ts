import { WORKBENCH_BUG_ALLOWED_TRANSITIONS, WORKBENCH_BUG_TARGET_STATUS, type WorkbenchBugStatus } from './workbenchBugContracts';
import type { BoardAssignee, BoardCard, BoardColumn, BoardColumnPageResponse, BoardGroup, BoardResponse, BoardStatus, WorkbenchGroupSortKey, WorkbenchMention } from '@/api/workbenchApi';
import { canMoveCard } from './boardModel';
import type { WorkbenchCardOpenTarget, WorkbenchMentionOpenActions, WorkbenchTransitionRequest } from './workbenchInteractionContracts';

export const WORKBENCH_LOCATED_CARD_HIGHLIGHT_DURATION_MS = 2400;

export function feedbackMentionURL(mention: WorkbenchMention): string | null {
    if (mention.objectType !== 'feedback' || !mention.objectId || !mention.spaceId) return null;
    const params = new URLSearchParams({ spaceId: mention.spaceId, comment: mention.id });
    if (mention.parentCommentId) params.set('parentComment', mention.parentCommentId);
    return `/project-space/feedbacks/${encodeURIComponent(mention.objectId)}?${params}`;
}

export function resolveWorkbenchCardOpenTarget(card: BoardCard): WorkbenchCardOpenTarget | null {
    if (card.kind === 'bug') {
        const bugId = card.bug?.id?.trim();
        const progress = card.bugProgress;
        const commentId = progress?.calculationState === 'VALID' && progress.abeeLocatable ? progress.abeeCommentId?.trim() : undefined;
        return bugId ? { kind: 'bug', bugId, ...(commentId ? { commentId } : {}) } : null;
    }
    const requirementId = card.parentRequirementId?.trim();
    const commentId = card.taskProgress?.abeeLocatable ? card.taskProgress.abeeCommentId?.trim() : undefined;
    return requirementId ? {
        kind: 'requirement', requirementId, workItemId: card.id,
        ...(commentId ? { commentId } : {}),
    } : null;
}

export async function openWorkbenchMention(mention: WorkbenchMention, actions: WorkbenchMentionOpenActions): Promise<void> {
    if (!actions.openDetail(mention)) return;
    if (mention.read) return;
    try {
        await actions.markRead(mention.id);
        await actions.refreshMentions();
    } catch {
        actions.notifyReadFailure();
    }
}

export function isWorkbenchBugRetrospectiveDrop(card: BoardCard | null, targetStatus: BoardStatus | null): boolean {
    return card?.kind === 'bug'
        && (card.bug?.discoveryPhase === 'prod' || card.bug?.discoveryPhase === 'canary')
        && (targetStatus === 'pending_review' || targetStatus === 'completed');
}

export function resolveWorkbenchDrop(card: BoardCard | null, targetStatus: BoardStatus | null): WorkbenchTransitionRequest | null {
    if (!card || card.canEdit === false || !targetStatus || targetStatus === card.status) return null;
    if (card.kind === 'bug') {
        if (isWorkbenchBugRetrospectiveDrop(card, targetStatus)) return null;
        const status = card.bug?.status as WorkbenchBugStatus;
        const next = WORKBENCH_BUG_TARGET_STATUS[targetStatus];
        const allowed: readonly string[] = WORKBENCH_BUG_ALLOWED_TRANSITIONS[status] ?? [];
        if (!card.bug?.id || !allowed.includes(next)) return null;
        return { cardId: card.id, sourceStatus: card.status, targetStatus, expectedUpdatedAt: card.updatedAt, bugId: card.bug.id, bugStatus: next };
    }
    if (!canMoveCard(card.status, targetStatus, card.source, card.taskKind)) return null;
    return {
        ...(card.source ? { source: card.source } : {}),
        cardId: card.id,
        sourceStatus: card.status,
        targetStatus,
        expectedUpdatedAt: card.updatedAt,
    };
}

export function updateOptimisticWorkbenchCardTitle(board: BoardResponse, cardId: string, title: string, updatedAt?: string): BoardResponse {
    return {
        ...board,
        columns: board.columns.map((column) => ({
            ...column,
            groups: column.groups.map((group) => ({
                ...group,
                cards: group.cards.map((card) => card.id === cardId
                    ? { ...card, title, updatedAt: updatedAt ?? card.updatedAt }
                    : card),
            })),
        })),
    };
}

export function updateOptimisticWorkbenchCardAssignee(
    board: BoardResponse,
    cardId: string,
    assignee: BoardAssignee | BoardAssignee[],
    updatedAt?: string,
): BoardResponse {
    return {
        ...board,
        columns: board.columns.map((column) => ({
            ...column,
            groups: column.groups.map((group) => ({
                ...group,
                cards: group.cards.map((card) => card.id === cardId
                    ? {
                        ...card, assignee: Array.isArray(assignee) ? assignee[0] ?? { id: '', name: '' } : assignee, updatedAt: updatedAt ?? card.updatedAt,
                        ...(Array.isArray(assignee) ? {
                            assignees: assignee,
                            assigneeUserIds: assignee.map(user => user.id),
                            recommendationRank: null,
                        } : card.assignees ? {
                            assignees: [assignee, ...card.assignees.filter(user => user.id !== card.assignee.id && user.id !== assignee.id)],
                            recommendationRank: null,
                        } : {}),
                    }
                    : card),
            })),
        })),
    };
}

export function reconcileSavedWorkbenchCardTitle(board: BoardResponse, card: BoardCard, title: string, responseUpdatedAt: string): BoardResponse {
    return updateOptimisticWorkbenchCardTitle(board, card.id, title, responseUpdatedAt);
}

export function updateOptimisticWorkbenchCardSchedule(
    board: BoardResponse,
    cardId: string,
    scheduleStart: string | undefined,
    scheduleEnd: string | undefined,
    updatedAt?: string,
): BoardResponse {
    return {
        ...board,
        columns: board.columns.map((column) => {
            const groups = consolidateWorkbenchColumnGroups(column).groups.map((group) => ({
                ...group,
                cards: group.cards.map((card) => card.id === cardId
                    ? { ...card, scheduleStart, scheduleEnd, updatedAt: updatedAt ?? card.updatedAt }
                    : card),
            }));
            return { ...column, groups };
        }),
    };
}

export function getWorkbenchTransitionFailureMessage(error: unknown, sourceLabel: string, targetLabel: string): string {
    const message = error instanceof Error ? error.message.toLowerCase() : '';
    if (message.includes('请先选择验收结果')) {
        return `请先打开任务详情选择验收结果，再将任务标记为已完成；卡片已恢复至「${sourceLabel}」`;
    }
    if (message.includes('system-managed') || message.includes('cannot be changed')) {
        return `该卡片状态由系统自动管理，暂时不能手动移动；已恢复至「${sourceLabel}」`;
    }
    if (message.includes('updated') || message.includes('conflict')) {
        return `卡片状态刚刚发生变化，已恢复至「${sourceLabel}」，请刷新后重试`;
    }
    if (message.includes('network') || message.includes('timeout') || message.includes('fetch')) {
        return `网络开小差了，卡片已恢复至「${sourceLabel}」，请稍后重试`;
    }
    if (message.includes('does not support') || message.includes('forbidden') || message.includes('invalid board target')) {
        return `当前状态不能移至「${targetLabel}」，卡片已恢复至「${sourceLabel}」`;
    }
    return `暂时无法移至「${targetLabel}」，卡片已恢复至「${sourceLabel}」，请稍后重试`;
}

export function scrollWorkbenchCardIntoView(root: HTMLElement | null, cardId: string, behavior: ScrollBehavior = 'smooth'): boolean {
    if (!root || !cardId) return false;
    const card = Array.from(root.querySelectorAll<HTMLElement>('[data-workbench-card-id]'))
        .find((element) => element.dataset.workbenchCardId === cardId);
    if (!card) return false;

    const rootRect = root.getBoundingClientRect();
    const cardRect = card.getBoundingClientRect();
    const top = Math.max(0, root.scrollTop + cardRect.top - rootRect.top - ((root.clientHeight - cardRect.height) / 2));
    root.scrollTo({ top, behavior });
    return true;
}

function groupIdentity(group: BoardGroup): string {
    const kind = group.kind ?? (group.source === 'independent' ? 'independent' : 'requirement');
    return `${kind}:${group.requirementId?.trim() ?? ''}`;
}

function compareGroupSortKeys(a: WorkbenchGroupSortKey, b: WorkbenchGroupSortKey): number {
    const compareText = (left = '', right = '') => left < right ? -1 : left > right ? 1 : 0;
    if (a.actionRank !== b.actionRank) return a.actionRank - b.actionRank;
    if (a.actionRank === 0) {
        return a.urgencyRank - b.urgencyRank
            || a.taskPriorityRank - b.taskPriorityRank
            || Number(!a.targetDate) - Number(!b.targetDate)
            || compareText(a.targetDate, b.targetDate)
            || compareText(a.createdAt, b.createdAt)
            || compareText(a.id, b.id);
    }
    return a.overdueRank - b.overdueRank
        || a.unscheduledRank - b.unscheduledRank
        || (a.unscheduledRank === 0 ? a.distanceDays - b.distanceDays || compareText(a.sortDate, b.sortDate) : 0)
        || compareText(a.id, b.id);
}

function sortBugGroups(groups: BoardGroup[]): BoardGroup[] {
    const rank = (group: BoardGroup) => group.kind === 'production_bug' ? 0 : group.source === 'independent' || group.kind === 'independent' ? 3 : group.kind === 'unlinked_bug' ? 2 : 1;
    return groups.map(group => ({ ...group, cards: [...group.cards].sort((a, b) => {
        if (a.kind !== b.kind) return a.kind === 'task' ? -1 : 1;
        if (a.kind !== 'bug') return 0;
        return Number(a.priority.slice(1)) - Number(b.priority.slice(1)) || (a.bug?.id ?? a.id).localeCompare(b.bug?.id ?? b.id);
    }) })).sort((a, b) => rank(a) - rank(b) || (rank(a) === 1 && a.sortKey && b.sortKey ? compareGroupSortKeys(a.sortKey, b.sortKey) : 0));
}

export function consolidateWorkbenchColumnGroups(column: BoardColumn): BoardColumn {
    const groups: BoardGroup[] = [];
    const indexes = new Map<string, number>();
    const seen = new Set<string>();
    for (const group of column.groups) {
        const key = groupIdentity(group);
        let index = indexes.get(key);
        if (index === undefined) {
            index = groups.length;
            indexes.set(key, index);
            groups.push({ ...group, requirementId: group.requirementId?.trim() || undefined, requirementTitle: group.requirementTitle.trim() || '未关联需求', cards: [] });
        }
        const merged = groups[index];
        const hasTask = group.cards.some(card => card.kind === 'task');
        const mergedHasTask = merged.cards.some(card => card.kind === 'task');
        if (group.sortKey && (!merged.sortKey || (hasTask && !mergedHasTask)
            || (hasTask === mergedHasTask && compareGroupSortKeys(group.sortKey, merged.sortKey) < 0))) {
            merged.sortKey = group.sortKey;
        }
        for (const card of group.cards) {
            if (seen.has(card.id)) continue;
            seen.add(card.id);
            groups[index].cards.push(card);
        }
    }
    return { ...column, groups: groups.filter(group => group.cards.length > 0) };
}

export function isWorkbenchBoardSnapshotMatch(board: BoardResponse, page: BoardColumnPageResponse): boolean {
    return board.boardVersion === page.boardVersion && board.recommendationVersion === page.recommendationVersion;
}

function sortServerDisplayOrder(groups: BoardGroup[]): BoardGroup[] {
    return groups.map(group => ({ ...group, cards: [...group.cards].sort((a, b) =>
        (a.displayOrder ?? Number.MAX_SAFE_INTEGER) - (b.displayOrder ?? Number.MAX_SAFE_INTEGER))
    })).sort((a, b) => (a.displayOrder ?? Number.MAX_SAFE_INTEGER) - (b.displayOrder ?? Number.MAX_SAFE_INTEGER));
}

export function mergeWorkbenchBoardColumnPage(board: BoardResponse, page: BoardColumnPageResponse): BoardResponse {
    if (!isWorkbenchBoardSnapshotMatch(board, page)) return board;
    return {
        ...board,
        generatedAt: page.generatedAt,
        columns: board.columns.map((column) => {
            if (column.status !== page.column.status) return column;
            const merged = consolidateWorkbenchColumnGroups({ ...column, groups: [...column.groups, ...page.column.groups] });
            return {
                ...merged,
                count: page.column.count,
                groups: board.boardVersion ? sortServerDisplayOrder(merged.groups) : sortBugGroups(merged.groups),
                nextCursor: page.column.nextCursor,
                hasMore: page.column.hasMore,
            };
        }),
    };
}

export function optimisticallyMoveWorkbenchCard(board: BoardResponse, request: WorkbenchTransitionRequest, transitionedAt = new Date().toISOString()): BoardResponse {
    const sourceColumn = board.columns.find((column) => column.status === request.sourceStatus);
    const sourceGroup = sourceColumn?.groups.find((group) => group.cards.some((card) => card.id === request.cardId));
    const sourceCard = sourceGroup?.cards.find((card) => card.id === request.cardId);
    if (!sourceColumn || !sourceGroup || !sourceCard) return board;

    const movedCard: BoardCard = {
        ...sourceCard,
        status: request.targetStatus,
        ...(sourceCard.bug && request.bugStatus ? { bug: { ...sourceCard.bug, status: request.bugStatus } } : {}),
        completedAt: request.targetStatus === 'completed' ? transitionedAt : sourceCard.completedAt,
    };
    return {
        ...board,
        columns: board.columns.map((column) => {
            if (column.status === request.sourceStatus) {
                return {
                    ...column,
                    count: Math.max(0, column.count - 1),
                    groups: column.groups
                        .map((group) => group === sourceGroup
                            ? { ...group, cards: group.cards.filter((card) => card.id !== request.cardId) }
                            : group)
                        .filter((group) => group.cards.length > 0),
                };
            }
            if (column.status !== request.targetStatus) return column;

            const targetGroups = column.groups.map(group => ({ ...group, cards: group.cards.filter(card => card.id !== request.cardId) }));
            const incomingSortKey = sourceGroup.sortKey && movedCard.kind === 'bug' ? {
                ...sourceGroup.sortKey, actionRank: 1, urgencyRank: 9, taskPriorityRank: 9,
                targetDate: undefined, createdAt: undefined, overdueRank: 1, unscheduledRank: 1,
                distanceDays: 0, sortDate: undefined, id: movedCard.bug?.id ?? movedCard.id,
            } : sourceGroup.sortKey?.id === movedCard.id ? sourceGroup.sortKey : undefined;
            const incomingGroup = { ...sourceGroup, sortKey: incomingSortKey, cards: [movedCard] };
            const grouped = consolidateWorkbenchColumnGroups({ ...column, groups: [...targetGroups, incomingGroup] });
            return {
                ...column,
                count: column.count + 1,
                // 新快照的业务排序归服务端；乐观移动后沿用现有刷新校准。
                groups: board.boardVersion ? grouped.groups : sortBugGroups(grouped.groups),
            };
        }),
    };
}

export function updateOptimisticWorkbenchCardVersion(board: BoardResponse, cardId: string, updatedAt: string): BoardResponse {
    return {
        ...board,
        columns: board.columns.map((column) => {
            const groups = consolidateWorkbenchColumnGroups(column).groups.map((group) => ({
                ...group,
                cards: group.cards.map((card) => card.id === cardId
                    ? { ...card, updatedAt, completedAt: card.status === 'completed' ? updatedAt : card.completedAt }
                    : card),
            }));
            return { ...column, groups };
        }),
    };
}

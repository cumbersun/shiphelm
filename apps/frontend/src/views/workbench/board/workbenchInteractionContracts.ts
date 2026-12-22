import type { BoardStatus, WorkbenchMention } from '@/api/workbenchApi';

export type WorkbenchTransitionFeedback =
    | { phase: 'idle' }
    | {
        phase: 'pending';
        cardId: string;
        sourceStatus: BoardStatus;
        targetStatus: BoardStatus;
    };

export type WorkbenchCardOpenTarget =
    | { kind: 'requirement'; requirementId: string; workItemId: string; commentId?: string }
    | { kind: 'bug'; bugId: string; commentId?: string };

export interface WorkbenchDragPayload {
    cardId: string;
    sourceStatus: BoardStatus;
    expectedUpdatedAt: string;
}

export interface WorkbenchTransitionRequest extends WorkbenchDragPayload {
    source?: 'independent';
    bugId?: string;
    bugStatus?: string;
    targetStatus: BoardStatus;
}

export interface WorkbenchMentionOpenActions {
    openDetail: (mention: WorkbenchMention) => boolean;
    markRead: (mentionId: string) => Promise<void>;
    refreshMentions: () => Promise<unknown>;
    notifyReadFailure: () => void;
}

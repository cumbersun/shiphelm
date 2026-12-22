import type { FeedbackDetail, FeedbackDraftInput } from '@/api/feedbackApi';

export type FeedbackParticipantRole = NonNullable<FeedbackDraftInput['participants']>[number]['roleCode'];

export type FeedbackParticipantField = {
    value: string[];
    displayedUserIds?: string[];
    disabled: boolean;
    required: boolean;
    error?: string;
    onDraftChange?: (ids: string[]) => void;
    onSelectionPreview?: (ids: string[] | null) => void;
    onSave: (ids: string[]) => Promise<boolean>;
};

export function feedbackParticipantsForRole(detail: FeedbackDetail, role: FeedbackParticipantRole) {
    return detail.participants.filter(person => person.roleCode.toLowerCase() === role.toLowerCase());
}

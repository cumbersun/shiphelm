/**
 * @file src/views/project-space/bugs/retrospective/retrospectiveDraft.ts
 * @module bugs/retrospective
 * @description BugRetrospectiveSection 的提交差异与字数校验，保持现有 Bug PATCH 合约。
 * @owner Steve-Tools-FE
 */
import type { PatchBugInput } from '@/api/bugApi';
import type { BugDetail, BugRetrospective } from '@/types/bug';
import { normalizeRetrospective } from './retrospectiveModel';
import { BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS, isRichTextOverLimit } from './retrospectiveRichTextLimit';

export function buildRetrospectiveSubmission(bug: BugDetail, draft: PatchBugInput): PatchBugInput {
    const patch: PatchBugInput = {};
    if (draft.note !== undefined && draft.note.trim() !== (bug.note ?? '').trim()) {
        patch.note = draft.note.trim();
    }
    if (draft.resolutionReason !== undefined && draft.resolutionReason !== (bug.resolution?.reason ?? '')) {
        patch.resolutionReason = draft.resolutionReason;
    }
    const before = normalizeRetrospective(bug.retrospective);
    const after = normalizeRetrospective({ ...before, ...draft.retrospective });
    const retrospective = Object.fromEntries(Object.entries(draft.retrospective ?? {}).filter(([key]) => (
        JSON.stringify(before[key as keyof BugRetrospective]) !== JSON.stringify(after[key as keyof BugRetrospective])
    )));
    if (Object.keys(retrospective).length) patch.retrospective = retrospective;
    return patch;
}

export function isRetrospectiveDraftOverLimit(draft: PatchBugInput): boolean {
    const text = [draft.note, ...Object.entries(draft.retrospective ?? {})
        .filter(([key]) => ['impactScope', 'codeImages', 'occurrence', 'solution', 'improvement'].includes(key))
        .map(([, value]) => value)];
    return text.some((value) => typeof value === 'string' && isRichTextOverLimit(value, BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS));
}

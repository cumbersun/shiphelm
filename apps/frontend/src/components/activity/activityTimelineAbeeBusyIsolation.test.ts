import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { isActivityAbeeBusy } from './activityAbeeMentionShared';

const panelPath = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    'ActivityTimelinePanel.tsx',
);
const threadPath = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    'ActivityCommentThread.tsx',
);
const editorPath = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    'ActivityRichTextEditor.tsx',
);
const composerPath = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    'ActivityComposer.tsx',
);

describe('ActivityTimelinePanel abee busy restrictions', () => {
    it('isActivityAbeeBusy is true while Abee is streaming or awaiting user', () => {
        expect(isActivityAbeeBusy([])).toBe(false);
        expect(isActivityAbeeBusy([{ status: 'completed' }])).toBe(false);
        expect(isActivityAbeeBusy([{ status: 'streaming' }])).toBe(true);
        expect(isActivityAbeeBusy([{ status: 'awaiting_user' }])).toBe(true);
        expect(isActivityAbeeBusy([{ status: 'error' }, { status: 'streaming' }])).toBe(true);
    });

    it('keeps composers enabled but disables @Abee and Abee reply while streaming', () => {
        const panelSource = readFileSync(panelPath, 'utf8');
        const threadSource = readFileSync(threadPath, 'utf8');
        const editorSource = readFileSync(editorPath, 'utf8');
        const composerSource = readFileSync(composerPath, 'utf8');

        expect(panelSource).toMatch(/isActivityAbeeBusy\(abeeReplies\)/);
        expect(panelSource).toMatch(/abeeMentionDisabled=\{abeeBusy\}/);
        expect(panelSource).toMatch(/abeeBusy=\{abeeBusy\}/);
        expect(panelSource).toMatch(/Abee 思考中，请稍后再 @Abee/);
        expect(panelSource).toMatch(/submitting=\{createComment\.isPending\}/);
        expect(panelSource).not.toMatch(/disabled=\{abeeBusy\}/);

        expect(threadSource).toMatch(/abeeBusy/);
        expect(threadSource).toMatch(/abeeMentionDisabled:\s*abeeBusy/);
        expect(threadSource).toMatch(/abeeMentionDisabled=\{abeeBusy\}/);
        expect(threadSource).toMatch(/disabled=\{replyDisabled\}/);
        expect(threadSource).toMatch(/abeeReplyDisabled=\{abeeBusy\}/);
        expect(threadSource).toMatch(/isAbeeActor\(target\.author\)/);
        expect(threadSource).toMatch(/submitting:\s*replySubmitting \|\| editing/);

        expect(editorSource).toMatch(/abeeMentionDisabled/);
        expect(composerSource).toMatch(/abeeMentionDisabled/);
    });
});

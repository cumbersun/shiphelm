import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { withImpliedAbeeMention } from './activityAbeeMentionShared';

const dir = path.dirname(fileURLToPath(import.meta.url));
const replySource = readFileSync(path.join(dir, 'ActivityAbeeLimenReply.tsx'), 'utf8');
const panelSource = readFileSync(path.join(dir, 'ActivityTimelinePanel.tsx'), 'utf8');
const threadSource = readFileSync(path.join(dir, 'ActivityCommentThread.tsx'), 'utf8');
const editorSource = readFileSync(path.join(dir, 'ActivityRichTextEditor.tsx'), 'utf8');
const composerSource = readFileSync(path.join(dir, 'ActivityComposer.tsx'), 'utf8');
const streamSource = readFileSync(path.join(dir, 'activityAbeeLimenStream.ts'), 'utf8');
const idleSource = readFileSync(path.join(dir, 'activityAbeeAwaitingIdle.ts'), 'utf8');

describe('ActivityAbeeLimenReply wiring', () => {
    it('reuses Overlay clarification and write-confirm cards', () => {
        expect(replySource).toMatch(/ClarificationCard/);
        expect(replySource).toMatch(/WriteConfirmCard/);
        expect(replySource).toMatch(/buildLimenTimeline/);
        expect(replySource).toMatch(/AgentMessageText/);
    });

    it('hides AgentThinkingBlock in activity replies (keeps 思考中 only)', () => {
        expect(replySource).toMatch(/思考中/);
        expect(replySource).not.toMatch(/AgentThinkingBlock/);
    });

    it('renders synced reply.content during limen streaming instead of hidden timeline only', () => {
        expect(replySource).toMatch(/useOptionalSharedLimenThreadStreamLive/);
        expect(replySource).toMatch(/streamRevision/);
        expect(replySource).toMatch(/streamActivitySignal/);
        expect(replySource).toMatch(/isLiveTurn/);
        expect(replySource).toMatch(/limenStream\?\.messages \?\? messages/);
        expect(replySource).toMatch(/resolution\?\.assistantText \|\| reply\.content/);
        expect(replySource).toMatch(/showPrimaryText/);
        expect(replySource).toMatch(/reply\.status === 'streaming'/);
        expect(replySource).toMatch(/key=\{reply\.id\}/);
        expect(replySource).not.toMatch(/streamBody\.length/);
    });

    it('aligns avatar with name and status in one header row', () => {
        expect(replySource).toMatch(/flex h-8 items-center gap-1[\s\S]*<Avatar/);
        expect(replySource).toMatch(/text-\[12px\] font-medium leading-\[1\.3\][\s\S]*Abee/);
        expect(replySource).toMatch(/text-\[12px\] font-normal leading-\[1\.3\][\s\S]*思考中/);
    });

    it('does not persist while awaiting user confirmation', () => {
        expect(streamSource).toMatch(/awaiting_user/);
        expect(streamSource).toMatch(/shouldPersistActivityAbeeReply/);
        expect(panelSource).toMatch(/continueAbeeAfterUserAction/);
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/shouldPersistActivityAbeeReply\(resolution\)/);
        expect(hostSource).toMatch(/pending\.phase = 'awaiting_user'/);
    });

    it('keeps the comment ActivityComposer after @Abee (no AgentComposer mode switch)', () => {
        expect(panelSource).not.toMatch(/AgentComposerWithUserLookup/);
        expect(threadSource).not.toMatch(/AgentComposerWithUserLookup/);
        expect(panelSource).not.toMatch(/\babeeMode\b/);
        expect(threadSource).not.toMatch(/\babeeMode\b/);
        expect(panelSource).toMatch(/ActivityComposer/);
        expect(threadSource).toMatch(/ActivityComposer/);
    });

    it('persists completed Abee answer as a reply under the user comment, not a new comment', () => {
        expect(panelSource).toMatch(/parentItemType:\s*'comment',\s*itemId:\s*commentId/);
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/createReply\.mutateAsync\(\{[^}]*userType:\s*'abee'/);
        expect(panelSource).not.toMatch(/createComment\.mutateAsync\(\{[^}]*userType:\s*'abee'/);
        expect(hostSource).not.toMatch(/createComment\.mutateAsync\(\{[^}]*userType:\s*'abee'/);
    });

    it('strips virtual abee id before persisting comment/reply edits', () => {
        expect(threadSource).toMatch(/withoutAbeeMentionIds\(payload\.mentionedUserIds\)/);
    });

    it('routes reply-to-Abee through limen even without an explicit @Abee', () => {
        expect(withImpliedAbeeMention([], { name: 'Abee' })).toEqual(['abee']);
        expect(withImpliedAbeeMention(['u-1'], { id: 'abee' })).toEqual(['u-1', 'abee']);
        expect(withImpliedAbeeMention(['abee'], { name: 'Abee' })).toEqual(['abee']);
        expect(withImpliedAbeeMention([], { name: '张三' })).toEqual([]);
        expect(withImpliedAbeeMention(undefined, null)).toEqual([]);
        expect(threadSource).toMatch(/withImpliedAbeeMention\(\s*payload\.mentionedUserIds,\s*recipient\.author/);
    });

    it('persists Abee answer under the user reply when continuing a thread (not under Abee itself)', () => {
        expect(panelSource).toMatch(/const created = await createReply\.mutateAsync/);
        expect(panelSource).toMatch(/created\.reply\?\.id/);
        expect(panelSource).toMatch(/parentItemType:\s*'reply',\s*itemId:\s*\w*[Rr]eplyId/);
        expect(panelSource).not.toMatch(/resolvedPersist = persist;/);
    });

    it('linkifies entity codes and resolves entities for activity limen replies', () => {
        expect(replySource).toMatch(/useLimenEntityResolution/);
        expect(replySource).toMatch(/linkifyEntityCodesInMarkdown/);
        expect(replySource).toMatch(/collectEntityItemsFromMessages/);
        expect(replySource).toMatch(/buildLimenTimeline\([\s\S]*resolvedEntities/);
    });

    it('forwards activity attachments and inline media to limen and persists file attachments on the user comment', () => {
        expect(panelSource).toMatch(/uploadActivityAttachmentsToLimen/);
        expect(panelSource).toMatch(/mergeActivityAttachmentsForLimen/);
        expect(panelSource).toMatch(/ensureActivityAttachmentsAreDraft/);
        expect(panelSource).toMatch(/stripAttachmentClientFields/);
        expect(panelSource).toMatch(/attachments:\s*apiAttachments/);
        expect(panelSource).toMatch(/files:\s*limenFiles/);
        expect(panelSource).toMatch(/limenApi\.submit\(finalText,\s*limenFiles\.length > 0 \? limenFiles : undefined\)/);
        expect(panelSource).toMatch(/buildActivityAbeePersistContent/);
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/buildAbeePersistContentWithEntityLinks/);
        expect(panelSource).toMatch(/payload\.attachments/);
        expect(panelSource).toMatch(/payload\.limenMediaAttachments/);
        expect(panelSource).toMatch(/uploadRetainedActivityAttachmentsToLimen/);
        expect(panelSource).toMatch(/payload\.retainedAttachments/);
        expect(editorSource).toMatch(/getEditorMediaAttachments/);
        expect(composerSource).toMatch(/retainedAttachmentIds: retainedAttachments\.map\(\(attachment\) => attachment\.id\),\s*retainedAttachments,/);
    });

    it('injects activity context tool-use rules into limen submit text', () => {
        expect(panelSource).toMatch(/ACTIVITY_ABEE_CONTEXT_RULES_BLOCK/);
        expect(panelSource).toMatch(/activityContextRulesBlock:\s*ACTIVITY_ABEE_CONTEXT_RULES_BLOCK/);
    });

    it('keeps streaming Abee replies inside the root thread even while replies are folded', () => {
        expect(threadSource).toContain('data-abee-replies="thread"');
        expect(threadSource).toContain('!expanded && !streamingAbeeReplies.length');
        expect(threadSource).toContain('onContinue={onContinueAbee}');
    });

    it('keeps stream revision on limen live hook for activity streaming cards', () => {
        expect(replySource).toMatch(/streamRevision/);
        expect(replySource).toMatch(/streamActivitySignal/);
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/limenLive\?\.streamRevision/);
    });

    it('does not copy every streaming token into abeeReplies', () => {
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/if \(resolution\.kind === 'awaiting_user'\) \{\s*setAbeeReplies/);
        expect(hostSource).not.toMatch(/resolution\.kind === 'streaming'\s*\|\|/);
    });

    it('auto-dismisses awaiting_user Abee cards after five minutes of inactivity', () => {
        expect(idleSource).toMatch(/ACTIVITY_ABEE_AWAITING_IDLE_MS = 5 \* 60 \* 1000/);
        expect(panelSource).toMatch(/armAbeeAwaitingIdleTimer/);
        expect(panelSource).toMatch(/dismissAbeeReplyDueToIdle/);
        expect(panelSource).toMatch(/USER_DISMISS_CARD_MESSAGE/);
        expect(panelSource).toMatch(/prev\.filter\(\(item\) => item\.id !== replyId\)/);
    });

    it('times out streaming Abee cards after five minutes without a settled reply', () => {
        expect(idleSource).toMatch(/ACTIVITY_ABEE_RUNNING_TIMEOUT_MS = 5 \* 60 \* 1000/);
        expect(idleSource).toMatch(/Abee 5分钟没响应，请重试/);
        expect(panelSource).toMatch(/armAbeeRunningTimeout/);
        expect(panelSource).toMatch(/dismissAbeeReplyDueToRunningTimeout/);
        expect(panelSource).toMatch(/limenApi\?\.stop\(\)/);
        expect(panelSource).toMatch(/ACTIVITY_ABEE_RUNNING_TIMEOUT_MESSAGE/);
    });

    it('disables @Abee and reply-to-Abee while Abee is busy but keeps normal comments enabled', () => {
        expect(panelSource).toMatch(/isActivityAbeeBusy/);
        expect(panelSource).toMatch(/abeeMentionDisabled=\{abeeBusy\}/);
        expect(threadSource).toMatch(/abeeMentionDisabled:\s*abeeBusy/);
        expect(threadSource).toMatch(/abeeMentionDisabled=\{abeeBusy\}/);
        expect(threadSource).toMatch(/disabled=\{replyDisabled\}/);
        expect(threadSource).toMatch(/abeeReplyDisabled=\{abeeBusy\}/);
        expect(editorSource).toMatch(/abeeMentionDisabled/);
    });

    it('invokes Abee after inline edit when the saved comment mentions Abee', () => {
        expect(threadSource).toMatch(/onInvokeAbeeAfterEdit/);
        expect(threadSource).toMatch(/isAbeeMentioned\(payload\.mentionedUserIds\)/);
        expect(threadSource).toMatch(/buildActivityAbeePersistContent/);
        expect(panelSource).toMatch(/invokeAbeeAfterEdit/);
        expect(panelSource).toMatch(/skipCreate:\s*true/);
        expect(panelSource).toMatch(/onInvokeAbeeAfterEdit=\{invokeAbeeAfterEdit\}/);
    });

    it('returns the created user reply id from @Abee limen reply path so the thread can scroll', () => {
        expect(panelSource).toMatch(/let createdUserItemId:\s*string\s*\|\s*undefined/);
        expect(panelSource).toMatch(/createdUserItemId\s*=\s*userReplyId/);
        expect(panelSource).toMatch(/return createdUserItemId/);
        expect(panelSource).toMatch(/return await sendAbeeViaLimen\(/);
    });

    it('persists and restores in-flight @Abee across same-entity page refresh', () => {
        expect(panelSource).toMatch(/writeActivityAbeeResume/);
        expect(panelSource).toMatch(/readActivityAbeeResume/);
        expect(panelSource).toMatch(/clearActivityAbeeResume/);
        expect(panelSource).toMatch(/adoptActivityThreadId\(snapshot\.threadId\)/);
        expect(panelSource).toMatch(/prev === activityEntityKey/);
        expect(panelSource).toMatch(/sawLoading:\s*false/);
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/shouldDeferActivityAbeeFinalize/);
        expect(streamSource).toMatch(/shouldDeferActivityAbeeFinalize/);
        expect(hostSource).toMatch(/isActivityAbeeTurnStillOpen/);
        expect(streamSource).toMatch(/isActivityAbeeTurnStillOpen/);
        expect(hostSource).toMatch(/keepPendingAlive/);
        // 刷新接回：禁止用 findLastHuman 把 resume baseline 改小，避免先闪上一轮文案
        expect(hostSource).toMatch(/resolveActivityAbeeBaselineAdvance/);
        expect(streamSource).toMatch(/resolveActivityAbeeBaselineAdvance/);
        expect(streamSource).toMatch(/storedBaseline >= messages\.length\) return null/);
    });

    it('waits for persisted Abee reply before removing the streaming card', () => {
        expect(threadSource).toMatch(/listedAbeeReplyIds/);
        expect(threadSource).toMatch(/excludeUnlistedAbeeReplies/);
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(hostSource).toMatch(/snapshotActivityThreadReplyIds/);
        expect(panelSource).toMatch(/setAbeeRevealGate/);
        expect(hostSource).toMatch(/waitForPersistedAbeeReplyVisible/);
        expect(hostSource).toMatch(/await waitForPersistedAbeeReplyVisible\(/);
        expect(hostSource).toMatch(/setAbeeReplies\(\(prev\) => prev\.filter\(\(item\) => item\.id !== replyId\)\)/);
        // 拉完列表再拆流式卡，拆完才露出正式回复（同一轮把 gate 清掉）。
        const persistTail = hostSource.slice(hostSource.indexOf('await waitForPersistedAbeeReplyVisible'));
        const dropStreamAt = persistTail.indexOf('setAbeeReplies((prev) => prev.filter((item) => item.id !== replyId))');
        const clearGateAt = persistTail.indexOf('setAbeeRevealGate(null)');
        expect(dropStreamAt).toBeGreaterThan(-1);
        expect(clearGateAt).toBeGreaterThan(dropStreamAt);
    });
});

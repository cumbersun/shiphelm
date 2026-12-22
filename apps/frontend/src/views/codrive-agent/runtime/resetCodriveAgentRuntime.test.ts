import assert from 'node:assert/strict';
import test from 'node:test';
import { AGENT_HALF_WIDTH_DEFAULT_RATIO } from '../agentHalfPanelResize';
import { useAgentOverlayStore } from '../store/agentOverlayStore';
import { useAgentQueueStore } from '../store/agentQueueStore';
import { useAgentSessionStore } from '../store/agentSessionStore';
import {
    beginAgentStream,
    resetAgentStreamRuntime,
} from './agentStreamRuntime';

test('authentication cleanup aborts transport and clears all user-scoped Agent state', async () => {
    resetAgentStreamRuntime();
    useAgentSessionStore.setState({
        threadId: 'thread_user_a',
        userId: 'user_a',
        bootstrapStatus: 'ready',
        messages: [
            {
                id: 'message_user_a',
                role: 'user',
                content: 'private message',
                createdAt: '2026-07-21T00:00:00.000Z',
            },
        ],
    });
    useAgentQueueStore.setState({
        items: [
            {
                id: 'queue_user_a',
                text: 'queued private message',
                createdAt: '2026-07-21T00:00:00.000Z',
                context: {
                    page_type: 'workbench',
                    page_context_id: 'global',
                },
                source: 'composer',
            },
        ],
    });
    useAgentOverlayStore.setState({
        open: true,
        mode: 'half',
        contextDetached: true,
        temporaryLayout: {
            reason: 'requirement_preview',
            open: true,
            mode: 'half',
        },
        uiState: 'running',
        progressText: '处理中',
        draft: 'private draft',
        halfWidthRatio: 0.42,
    });

    const stream = beginAgentStream();
    assert.ok(stream);
    let aborted = false;
    stream.controller.signal.addEventListener('abort', () => {
        aborted = true;
    });

    const modulePath = './resetCodriveAgentRuntime.ts';
    const lifecycle = await import(modulePath).catch(() => null);
    assert.ok(lifecycle, 'Agent lifecycle reset must exist');

    lifecycle.resetCodriveAgentRuntime();
    lifecycle.resetCodriveAgentRuntime();

    const session = useAgentSessionStore.getState();
    const overlay = useAgentOverlayStore.getState();
    assert.equal(aborted, true);
    assert.equal(session.threadId, null);
    assert.equal(session.userId, null);
    assert.deepEqual(session.messages, []);
    assert.deepEqual(useAgentQueueStore.getState().items, []);
    assert.equal(overlay.open, false);
    assert.equal(overlay.mode, 'drawer');
    assert.equal(overlay.contextDetached, false);
    assert.equal(overlay.temporaryLayout, null);
    assert.equal(overlay.uiState, 'idle');
    assert.equal(overlay.progressText, null);
    assert.equal(overlay.draft, '');
    assert.equal(overlay.halfWidthRatio, AGENT_HALF_WIDTH_DEFAULT_RATIO);
});

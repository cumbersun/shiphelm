import assert from 'node:assert/strict';
import test, { beforeEach } from 'node:test';
import { clearLimenConversation } from './clearLimenConversation';
import { useAgentOverlayStore } from './store/agentOverlayStore';
import { useLimenSessionStore } from './store/limenSessionStore';

beforeEach(() => {
    useLimenSessionStore.setState({ threadId: null, resumeAttempted: false });
    useAgentOverlayStore.setState({ draft: '', draftMentions: [] });
});

test('clearLimenConversation drops threadId and overlay draft like startNewChat', () => {
    useLimenSessionStore.getState().setThreadId('thread-old');
    useAgentOverlayStore.getState().setDraft('还没发出的草稿');

    clearLimenConversation();

    assert.equal(useLimenSessionStore.getState().threadId, null);
    assert.equal(useLimenSessionStore.getState().resumeAttempted, true);
    assert.equal(useAgentOverlayStore.getState().draft, '');
});

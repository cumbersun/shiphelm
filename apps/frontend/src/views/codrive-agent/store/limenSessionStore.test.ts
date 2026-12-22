import assert from 'node:assert/strict';
import test, { beforeEach } from 'node:test';
import { useLimenSessionStore } from './limenSessionStore';

beforeEach(() => {
    useLimenSessionStore.setState({ threadId: null, resumeAttempted: false });
});

test('starts with no threadId and resumeAttempted false', () => {
    const state = useLimenSessionStore.getState();
    assert.equal(state.threadId, null);
    assert.equal(state.resumeAttempted, false);
});

test('setThreadId updates threadId and marks resumeAttempted true, regardless of value', () => {
    useLimenSessionStore.getState().setThreadId('thread-1');
    assert.equal(useLimenSessionStore.getState().threadId, 'thread-1');
    assert.equal(useLimenSessionStore.getState().resumeAttempted, true);

    // "新建会话"会显式传 null——同样要标记 resumeAttempted，防止自动恢复逻辑
    // 之后又把这个主动清空的 null 覆盖回旧会话。
    useLimenSessionStore.getState().setThreadId(null);
    assert.equal(useLimenSessionStore.getState().threadId, null);
    assert.equal(useLimenSessionStore.getState().resumeAttempted, true);
});

test('markResumeAttempted only flips the flag, leaves threadId untouched', () => {
    useLimenSessionStore.getState().markResumeAttempted();
    assert.equal(useLimenSessionStore.getState().threadId, null);
    assert.equal(useLimenSessionStore.getState().resumeAttempted, true);
});

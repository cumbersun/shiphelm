import assert from 'node:assert/strict';
import test from 'node:test';
import { useAgentSessionStore } from './agentSessionStore';

test('only the detail page that owns the context override can clear it', () => {
    const store = useAgentSessionStore.getState();
    store.resetSession();
    store.setContextOverride({
        context: {
            page_type: 'bug_detail',
            page_context_id: 'BUG-1',
            entity: { type: 'bug_detail', id: 'BUG-1', title: '天气' },
        },
        label: 'BUG · 天气',
    });

    store.clearContextOverride('requirement_detail', 'REQ-1');
    assert.equal(
        useAgentSessionStore.getState().contextOverride?.label,
        'BUG · 天气',
    );

    store.clearContextOverride('bug_detail', 'BUG-1');
    assert.equal(useAgentSessionStore.getState().contextOverride, null);
    store.resetSession();
});

test('clears page chips only when the page context identity changes', () => {
    const store = useAgentSessionStore.getState();
    store.resetSession();
    store.setCurrentContext(
        {
            page_type: 'requirement_detail',
            page_context_id: 'REQ-1',
            entity: { type: 'requirement_detail', id: 'REQ-1', version: '1' },
        },
        '需求详情',
    );
    store.dispatchStream({
        type: 'SET_CHIPS',
        chips: [
            {
                chip_key: 'urge_owner',
                label: '催办',
                source: 'server',
            },
        ],
    });
    store.setChipsStatus('ready');

    store.setCurrentContext(
        {
            page_type: 'requirement_detail',
            page_context_id: 'REQ-1',
            entity: { type: 'requirement_detail', id: 'REQ-1', version: '2' },
        },
        '需求详情',
    );
    assert.equal(useAgentSessionStore.getState().chips[0]?.chip_key, 'urge_owner');

    store.setCurrentContext(
        { page_type: 'workbench', page_context_id: 'global' },
        '工作台',
    );
    const switched = useAgentSessionStore.getState();
    assert.deepEqual(switched.chips, []);
    assert.equal(switched.chipsStatus, 'idle');
    store.resetSession();
});

test('keeps chips while route history reloads', () => {
    const store = useAgentSessionStore.getState();
    store.dispatchStream({
        type: 'SET_CHIPS',
        chips: [
            {
                chip_key: 'confirm_schedule',
                label: '确认排期',
                message: '确认排期',
                source: 'server',
            },
        ],
    });
    store.setChipsStatus('loading');

    store.replaceMessagesFromHistory([], {
        scopeKey: 'thr_1|requirement:REQ-1',
        nextCursor: null,
    });

    const state = useAgentSessionStore.getState();
    assert.equal(state.chips[0]?.chip_key, 'confirm_schedule');
    assert.equal(state.chipsStatus, 'loading');
    state.resetSession();
});

test('restores user mention snapshots from message history', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory(
        [
            {
                message_id: 'msg_user_mention',
                thread_id: 'thr_1',
                role: 'user',
                status: 'completed',
                content: '请 @test-dev 处理',
                mentions: [
                    {
                        type: 'user',
                        id: 'user-1',
                        user_key: 'test-dev',
                        label: '测试-DEV',
                    },
                ],
                created_at: '2026-07-22T10:00:00.000Z',
            },
        ],
        { force: true },
    );

    assert.equal(
        useAgentSessionStore.getState().messages[0]?.mentions?.[0]?.id,
        'user-1',
    );
    useAgentSessionStore.getState().resetSession();
});

test('restores entity list from persisted history messages', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory(
        [
            {
                message_id: 'msg_entities',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'completed',
                content: '查询到相关需求。',
                entity_list: [
                    {
                        type: 'requirement',
                        id: 'REQ-1',
                        title: '支付网关接入',
                        route_key: 'requirement_detail',
                    },
                ],
                created_at: '2026-07-20T10:00:00.000Z',
            },
        ],
        { force: true },
    );

    assert.deepEqual(useAgentSessionStore.getState().messages[0]?.entityList, [
        {
            type: 'requirement',
            id: 'REQ-1',
            title: '支付网关接入',
            routeKey: 'requirement_detail',
        },
    ]);
    useAgentSessionStore.getState().resetSession();
});

test('restores confirmation and failed action-result cards from history presentation', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory(
        [
            {
                message_id: 'msg_result',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'failed',
                content: '节点分配失败，请确认该用户已加入项目。',
                presentation: {
                    kind: 'action_result',
                    action_id: 'act_1',
                    status: 'failed',
                    text: '节点分配失败，请确认该用户已加入项目。',
                    error_code: 'PERMISSION_DENIED',
                    error_message: '指定用户不属于当前项目',
                },
                created_at: '2026-07-22T10:01:00.000Z',
            },
            {
                message_id: 'msg_confirm',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'completed',
                content: '请确认分配。',
                presentation: {
                    kind: 'confirm',
                    action_id: 'act_1',
                    token: 'cfm_1',
                    expires_at: '2026-07-22T11:00:00.000Z',
                    action_status: 'failed',
                },
                created_at: '2026-07-22T10:00:00.000Z',
            },
        ] as any,
        { force: true },
    );

    const [confirm, result] = useAgentSessionStore.getState().messages;
    assert.equal(confirm?.kind, 'confirm');
    assert.equal(confirm?.actionId, 'act_1');
    assert.equal(confirm?.token, 'cfm_1');
    assert.equal(confirm?.expiresAt, '2026-07-22T11:00:00.000Z');
    assert.equal(confirm?.confirmationStatus, 'failed');
    assert.equal(result?.kind, 'action_result');
    assert.equal(result?.actionStatus, 'failed');
    assert.equal(result?.errorCode, 'PERMISSION_DENIED');
    assert.equal(result?.errorMessage, '指定用户不属于当前项目');
    useAgentSessionStore.getState().resetSession();
});

test('does not render an empty assistant bubble from legacy history', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory(
        [
            {
                message_id: 'msg_empty',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'completed',
                content: '',
                created_at: '2026-07-22T10:00:00.000Z',
            },
        ],
        { force: true },
    );

    assert.deepEqual(useAgentSessionStore.getState().messages, []);
    useAgentSessionStore.getState().resetSession();
});

test('replaces legacy failed history exceptions with friendly copy', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory(
        [
            {
                message_id: 'msg_legacy_provider_error',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'failed',
                content:
                    'Failed after 3 attempts. Last error: AI_APICallError: "服务暂时不可用"',
                created_at: '2026-07-22T10:00:00.000Z',
            },
        ],
        { force: true },
    );

    const restored = useAgentSessionStore.getState().messages[0];
    assert.equal(restored?.kind, 'error');
    assert.equal(restored?.content, '智能助手服务暂时不可用，请稍后重试');
    assert.doesNotMatch(restored?.content ?? '', /AI_APICallError|3 attempts/);
    useAgentSessionStore.getState().resetSession();
});

test('stores the next cursor and prepends older history without duplicates', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory(
        [
            {
                message_id: 'msg_4',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'completed',
                content: '最新回复',
                created_at: '2026-07-22T10:04:00.000Z',
            },
            {
                message_id: 'msg_3',
                thread_id: 'thr_1',
                role: 'user',
                status: 'completed',
                content: '最新问题',
                created_at: '2026-07-22T10:03:00.000Z',
            },
        ],
        {
            force: true,
            scopeKey: 'thr_1|requirement:REQ-1',
            nextCursor: 'msg_3',
        },
    );

    assert.equal(useAgentSessionStore.getState().historyNextCursor, 'msg_3');
    assert.equal(useAgentSessionStore.getState().historyHasMore, true);

    useAgentSessionStore.getState().appendOlderMessagesFromHistory(
        [
            {
                message_id: 'msg_3',
                thread_id: 'thr_1',
                role: 'user',
                status: 'completed',
                content: '重复边界消息',
                created_at: '2026-07-22T10:03:00.000Z',
            },
            {
                message_id: 'msg_2',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'completed',
                content: '更早回复',
                created_at: '2026-07-22T10:02:00.000Z',
            },
            {
                message_id: 'msg_1',
                thread_id: 'thr_1',
                role: 'user',
                status: 'completed',
                content: '更早问题',
                created_at: '2026-07-22T10:01:00.000Z',
            },
        ],
        {
            scopeKey: 'thr_1|requirement:REQ-1',
            nextCursor: null,
        },
    );

    const state = useAgentSessionStore.getState();
    assert.deepEqual(
        state.messages.map((message) => message.id),
        ['msg_1', 'msg_2', 'msg_3', 'msg_4'],
    );
    assert.equal(state.historyNextCursor, null);
    assert.equal(state.historyHasMore, false);
    assert.equal(state.historyOlderStatus, 'idle');
    useAgentSessionStore.getState().resetSession();
});

test('ignores an older history response from a stale scope', () => {
    useAgentSessionStore.getState().replaceMessagesFromHistory([], {
        force: true,
        scopeKey: 'scope-current',
        nextCursor: 'cursor-current',
    });

    useAgentSessionStore.getState().appendOlderMessagesFromHistory(
        [
            {
                message_id: 'msg_stale',
                thread_id: 'thr_1',
                role: 'assistant',
                status: 'completed',
                content: '旧范围消息',
                created_at: '2026-07-22T09:00:00.000Z',
            },
        ],
        { scopeKey: 'scope-stale', nextCursor: null },
    );

    const state = useAgentSessionStore.getState();
    assert.deepEqual(state.messages, []);
    assert.equal(state.historyNextCursor, 'cursor-current');
    useAgentSessionStore.getState().resetSession();
});

test('clearMessages removes visible history and all conversation transients', () => {
    useAgentSessionStore.setState({
        messages: [
            {
                id: 'msg_1',
                role: 'assistant',
                content: '待清理消息',
                createdAt: '2026-07-21T00:00:00.000Z',
            },
        ],
        uiState: 'waiting_user',
        pendingConfirm: {
            actionId: 'act_1',
            token: 'cfm_1',
            expiresAt: '2026-07-21T01:00:00.000Z',
            summary: '待确认操作',
        },
        navigationPending: { routeKey: 'workbench' },
        boundObjectId: 'requirement:REQ-1',
        boundPageType: 'requirement_detail',
        boundPageContextId: 'REQ-1',
        boundEntity: { type: 'requirement', id: 'REQ-1' },
        activeThinking: {
            runId: 'run_1',
            status: 'done',
            steps: [],
            summary: '已处理',
        },
    });

    useAgentSessionStore.getState().clearMessages();

    const state = useAgentSessionStore.getState();
    assert.deepEqual(state.messages, []);
    assert.equal(state.uiState, 'idle');
    assert.equal(state.pendingConfirm, null);
    assert.equal(state.navigationPending, null);
    assert.equal(state.activeThinking, null);
    assert.equal(state.boundObjectId, null);
    assert.equal(state.boundEntity, null);
    assert.equal(state.historyStatus, 'ready');
    useAgentSessionStore.getState().resetSession();
});

import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isActiveRunConflictEvent,
    normalizeAgentEvent,
    parseSseDataJson,
} from './codriveAgentSse';

test('parseSseDataJson reads 02 shell', () => {
    const shell = parseSseDataJson(
        JSON.stringify({
            event_id: 'evt_001',
            thread_id: 'thr_user_001',
            run_id: 'run_001',
            object_id: 'requirement_detail:REQ-A',
            event: 'message_delta',
            created_at: '2026-07-08T10:00:00+08:00',
            payload: {
                message_id: 'msg_ai_001',
                text: null,
                status: 'streaming',
                data: { delta: '你好' },
                error: null,
            },
        }),
    );
    assert.ok(shell);
    assert.equal(shell!.event, 'message_delta');
    assert.equal(shell!.payload.data.delta, '你好');
});

test('normalizeAgentEvent maps progress with tool fields', () => {
    const data = JSON.stringify({
        event_id: 'evt_p',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirement_detail:REQ-A',
        event: 'progress',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: null,
            text: '调用工具：查询需求',
            status: 'running',
            data: {
                step: 'mcp_query_requirement',
                tool_name: 'platform_get_requirement',
                tool_status: 'running',
                detail: '读取节点状态',
            },
            error: null,
        },
    });
    const ev = normalizeAgentEvent({ event: 'progress', data });
    assert.equal(ev?.type, 'progress');
    if (ev?.type === 'progress') {
        assert.equal(ev.step, 'mcp_query_requirement');
        assert.equal(ev.toolName, 'platform_get_requirement');
        assert.equal(ev.toolStatus, 'running');
        assert.equal(ev.detail, '读取节点状态');
    }
});

test('normalizeAgentEvent projects tool_call into an existing progress step', () => {
    const data = JSON.stringify({
        event_id: 'evt_tool_running',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'bugs_list:global',
        event: 'tool_call',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: null,
            text: '正在查找相关 Bug',
            status: 'running',
            data: { tool_name: 'codrive.bug.search' },
            error: null,
        },
    });

    const ev = normalizeAgentEvent({ event: 'tool_call', data });

    assert.equal(ev?.type, 'progress');
    if (ev?.type === 'progress') {
        assert.equal(ev.text, '正在查找相关 Bug');
        assert.equal(ev.step, 'tool:codrive.bug.search');
        assert.equal(ev.toolName, 'codrive.bug.search');
        assert.equal(ev.toolStatus, 'running');
    }
});

test('normalizeAgentEvent safely handles a legacy tool_call without display copy', () => {
    const data = JSON.stringify({
        event_id: 'evt_tool_succeeded',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'projects_list:global',
        event: 'tool_call',
        created_at: '2026-07-08T10:00:01+08:00',
        payload: {
            message_id: null,
            text: null,
            status: 'succeeded',
            data: { tool_name: 'codrive.project.list' },
            error: null,
        },
    });

    const ev = normalizeAgentEvent({ event: 'tool_call', data });

    assert.equal(ev?.type, 'progress');
    if (ev?.type === 'progress') {
        assert.equal(ev.text, '正在整理处理结果');
        assert.equal(ev.toolStatus, 'succeeded');
        assert.doesNotMatch(ev.text ?? '', /codrive\.project\.list/);
    }
});

test('normalizeAgentEvent maps message_delta', () => {
    const data = JSON.stringify({
        event_id: 'evt_001',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirement_detail:REQ-A',
        event: 'message_delta',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: 'msg_ai_001',
            text: null,
            status: 'streaming',
            data: { delta: '增量' },
            error: null,
        },
    });
    const ev = normalizeAgentEvent({ event: 'message_delta', data });
    assert.equal(ev?.type, 'message_delta');
    if (ev?.type === 'message_delta') {
        assert.equal(ev.delta, '增量');
        assert.equal(ev.messageId, 'msg_ai_001');
    }
});

test('normalizeAgentEvent falls back to payload.text for message_delta', () => {
    const data = JSON.stringify({
        event_id: 'evt_001b',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirement_detail:REQ-A',
        event: 'message_delta',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: 'msg_ai_001',
            text: '兼容增量',
            status: 'streaming',
            data: {},
            error: null,
        },
    });
    const ev = normalizeAgentEvent({ event: 'message_delta', data });
    assert.equal(ev?.type, 'message_delta');
    if (ev?.type === 'message_delta') {
        assert.equal(ev.delta, '兼容增量');
        assert.equal(ev.messageId, 'msg_ai_001');
    }
});

test('normalizeAgentEvent maps entity_list from message_completed', () => {
    const data = JSON.stringify({
        event_id: 'evt_entities',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirements_list:global',
        event: 'message_completed',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: 'msg_ai_entities',
            text: null,
            status: 'completed',
            data: {
                content: '查询到相关记录。',
                entity_list: [
                    {
                        type: 'requirement',
                        id: 'req_1',
                        title: '支付网关接入',
                        subtitle: 'REQ-1 · in_progress',
                        route_key: 'requirement_detail',
                    },
                ],
            },
            error: null,
        },
    });

    const ev = normalizeAgentEvent({ event: 'message_completed', data });
    assert.equal(ev?.type, 'message_completed');
    if (ev?.type === 'message_completed') {
        assert.deepEqual(ev.entityList, [
            {
                type: 'requirement',
                id: 'req_1',
                title: '支付网关接入',
                subtitle: 'REQ-1 · in_progress',
                routeKey: 'requirement_detail',
            },
        ]);
    }
});

test('normalizeAgentEvent maps confirm_required', () => {
    const data = JSON.stringify({
        event_id: 'evt_002',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirement_detail:REQ-A',
        event: 'confirm_required',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: 'msg_ai_002',
            text: '是否催办？',
            status: 'waiting_user',
            data: {
                action_id: 'act_001',
                token: 'cfm_001',
                interaction_id: 'cfm_001',
                expires_at: '2026-07-08T10:10:00+08:00',
                target: { type: 'requirement', id: 'REQ-A', title: '支付' },
            },
            error: null,
        },
    });
    const ev = normalizeAgentEvent({ event: 'confirm_required', data });
    assert.equal(ev?.type, 'confirm_required');
    if (ev?.type === 'confirm_required') {
        assert.equal(ev.actionId, 'act_001');
        assert.equal(ev.token, 'cfm_001');
        assert.equal(ev.interactionId, 'cfm_001');
        assert.equal(ev.target?.id, 'REQ-A');
    }
});

test('normalizeAgentEvent keeps a create confirmation target with a title and no id', () => {
    const data = JSON.stringify({
        event_id: 'evt_create_confirm',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirements_list:global',
        event: 'confirm_required',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: 'msg_ai_create_confirm',
            text: '是否创建需求？',
            status: 'waiting_user',
            data: {
                action_id: 'act_create',
                token: 'cfm_create',
                expires_at: '2026-07-08T10:10:00+08:00',
                target: { type: 'requirement', title: '支付网关二期' },
            },
            error: null,
        },
    });

    const event = normalizeAgentEvent({ event: 'confirm_required', data });

    assert.equal(event?.type, 'confirm_required');
    if (event?.type === 'confirm_required') {
        assert.deepEqual(event.target, {
            type: 'requirement',
            title: '支付网关二期',
        });
    }
});

test('normalizeAgentEvent accepts the legacy wrapped successful action result', () => {
    const data = JSON.stringify({
        event_id: 'evt_action_legacy',
        thread_id: 'thr_user_001',
        run_id: 'run_action_001',
        object_id: 'requirement_detail:REQ-A',
        event: 'action_result',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: null,
            text: null,
            status: 'completed',
            data: {
                ok: true,
                result: {
                    action_id: 'act_legacy_001',
                    status: 'succeeded',
                },
            },
            error: null,
        },
    });

    const ev = normalizeAgentEvent({ event: 'action_result', data });
    assert.equal(ev?.type, 'action_result');
    if (ev?.type === 'action_result') {
        assert.equal(ev.status, 'succeeded');
        assert.equal(ev.actionId, 'act_legacy_001');
    }
});

test('normalizeAgentEvent maps run_completed', () => {
    const data = JSON.stringify({
        event_id: 'evt_003',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'requirement_detail:REQ-A',
        event: 'run_completed',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: null,
            text: null,
            status: 'waiting_user',
            data: { run_status: 'waiting_user' },
            error: null,
        },
    });
    const ev = normalizeAgentEvent({ event: 'run_completed', data });
    assert.equal(ev?.type, 'run_completed');
    if (ev?.type === 'run_completed') {
        assert.equal(ev.status, 'waiting_user');
    }
});

test('recognizes ACTIVE_RUN_EXISTS from a failed run_completed', () => {
    const data = JSON.stringify({
        event_id: 'evt_active',
        thread_id: 'thr_user_001',
        run_id: 'run_unknown',
        object_id: 'requirement_detail:REQ-A',
        event: 'run_completed',
        created_at: '2026-07-27T00:00:00+08:00',
        payload: {
            message_id: null,
            text: '已有进行中的请求，请稍候再试',
            status: 'failed',
            data: { run_status: 'failed' },
            error: {
                code: 'ACTIVE_RUN_EXISTS',
                message: '已有进行中的请求，请稍候再试',
                retryable: true,
            },
        },
    });
    const event = normalizeAgentEvent({ event: 'run_completed', data });
    assert.ok(event);
    assert.equal(isActiveRunConflictEvent(event), true);
});

test('rejects legacy event names as unknown when shell.event is custom', () => {
    const data = JSON.stringify({
        event_id: 'evt_x',
        thread_id: 'thr_user_001',
        run_id: 'run_001',
        object_id: 'x',
        event: 'token',
        created_at: '2026-07-08T10:00:00+08:00',
        payload: {
            message_id: null,
            text: null,
            status: '',
            data: {},
            error: null,
        },
    });
    const ev = normalizeAgentEvent({ event: 'token', data });
    assert.equal(ev?.type, 'unknown');
});

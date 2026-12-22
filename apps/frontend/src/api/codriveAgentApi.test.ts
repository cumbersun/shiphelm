import assert from 'node:assert/strict';
import test from 'node:test';
import { streamMessage } from './codriveAgentApi';
import type { AgentError, AgentStreamEvent } from './codriveAgentTypes';

function activeRunResponse(): Response {
    const encoder = new TextEncoder();
    const envelope = {
        event_id: 'evt_active',
        thread_id: 'thr_1',
        run_id: 'run_unknown',
        object_id: 'requirement_detail:REQ-1',
        event: 'run_completed',
        created_at: '2026-07-27T00:00:00.000Z',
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
    };
    const body = new ReadableStream<Uint8Array>({
        start(controller) {
            controller.enqueue(
                encoder.encode(
                    `event: run_completed\ndata: ${JSON.stringify(envelope)}\n\n`,
                ),
            );
            controller.close();
        },
    });
    return new Response(body, {
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' },
    });
}

test('streamMessage routes ACTIVE_RUN_EXISTS through onError', async () => {
    const originalFetch = globalThis.fetch;
    const events: AgentStreamEvent[] = [];
    const errors: Array<AgentError | Error> = [];
    let doneCount = 0;
    globalThis.fetch = (async () => activeRunResponse()) as typeof fetch;

    try {
        await streamMessage(
            'thr_1',
            {
                text: '第二个窗口发送',
                context: {
                    page_type: 'requirement_detail',
                    page_context_id: 'REQ-1',
                },
            },
            {
                onEvent: (event) => events.push(event),
                onError: (error) => errors.push(error),
                onDone: () => {
                    doneCount += 1;
                },
            },
        );
    } finally {
        globalThis.fetch = originalFetch;
    }

    assert.equal(events.length, 0);
    assert.equal(errors.length, 1);
    assert.deepEqual(errors[0], {
        code: 'ACTIVE_RUN_EXISTS',
        message: '已有进行中的请求，请稍候再试',
        retryable: true,
        details: {},
    });
    assert.equal(doneCount, 1);
});

import assert from 'node:assert/strict';
import test from 'node:test';

test('one consumer can abort the stream started by another consumer', async () => {
    const modulePath = './agentStreamRuntime.ts';
    const runtime = await import(modulePath).catch(() => null);

    assert.ok(runtime, 'shared agent stream runtime must exist');

    runtime.resetAgentStreamRuntime();
    const started = runtime.beginAgentStream();
    assert.ok(started);

    let aborted = false;
    started.controller.signal.addEventListener('abort', () => {
        aborted = true;
    });

    const invalidationGeneration = runtime.abortActiveAgentStream();

    assert.equal(aborted, true);
    assert.equal(
        runtime.isAgentStreamGenerationCurrent(started.generation),
        false,
    );
    assert.equal(
        runtime.isAgentStreamGenerationCurrent(invalidationGeneration),
        true,
    );
});

test('a newer stream generation rejects stale completion callbacks', async () => {
    const modulePath = './agentStreamRuntime.ts';
    const runtime = await import(modulePath).catch(() => null);

    assert.ok(runtime, 'shared agent stream runtime must exist');

    runtime.resetAgentStreamRuntime();
    const first = runtime.beginAgentStream();
    assert.ok(first);
    runtime.abortActiveAgentStream();

    const second = runtime.beginAgentStream();
    assert.ok(second);
    assert.equal(runtime.completeAgentStream(first.generation), false);
    assert.equal(runtime.isAgentStreamGenerationCurrent(second.generation), true);
    assert.equal(runtime.completeAgentStream(second.generation), true);
});

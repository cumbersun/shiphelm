import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(
    new URL('./agentQueueStore.ts', import.meta.url),
    'utf8',
);

test('preserves a skill chip trigger while the message waits in the queue', () => {
    assert.match(source, /trigger\?: AgentMessageTrigger/);
    assert.match(
        source,
        /enqueue:\s*\(raw, context, source = 'composer', trigger\)\s*=>/,
    );
    assert.match(source, /trigger:\s*trigger\s*\?\s*\{ \.\.\.trigger \}\s*:\s*undefined/);
});

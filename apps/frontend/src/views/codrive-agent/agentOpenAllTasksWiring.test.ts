import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
const agentRouteSource = readFileSync(
    new URL('./navigation/resolveAgentRoute.ts', import.meta.url),
    'utf8',
);

test('Agent show-all-tasks navigation opens the existing task panel view', () => {
    assert.match(
        agentRouteSource,
        /search\.set\('agentShowAllTasks', '1'\);/,
    );
});

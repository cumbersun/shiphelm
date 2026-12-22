import assert from 'node:assert/strict';
import test from 'node:test';
import { getWorkItemsRefetchInterval } from './workItemsQueryPolicy.ts';

test('does not poll work-items when rows are in progress', () => {
    const interval = getWorkItemsRefetchInterval({
        items: [
            { id: 'work-item-1', status: 'in_progress' },
        ],
    });

    assert.equal(interval, false);
});

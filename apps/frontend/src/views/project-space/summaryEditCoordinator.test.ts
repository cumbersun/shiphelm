import assert from 'node:assert/strict';
import test from 'node:test';
import { createSummaryEditCoordinator } from './summaryEditCoordinator';

test('saving one summary waits for the other editor, then refreshes once', () => {
    const coordinator = createSummaryEditCoordinator();
    let refreshCount = 0;
    coordinator.setRefresh(() => { refreshCount += 1; });

    coordinator.editorChanged('A', true);
    coordinator.editorChanged('B', true);
    coordinator.summarySaved();
    coordinator.editorChanged('A', false);
    assert.equal(refreshCount, 0);
    coordinator.summarySaved();
    coordinator.editorChanged('B', false);
    assert.equal(refreshCount, 1);
});

test('a pending refresh runs when the remaining editor is cancelled', () => {
    const coordinator = createSummaryEditCoordinator();
    let refreshCount = 0;
    coordinator.setRefresh(() => { refreshCount += 1; });
    coordinator.editorChanged('A', true);
    coordinator.editorChanged('B', true);
    coordinator.summarySaved();
    coordinator.editorChanged('A', false);
    coordinator.editorChanged('B', false);
    assert.equal(refreshCount, 1);
});

test('the first title click during editing is consumed even if save finishes before click', () => {
    const coordinator = createSummaryEditCoordinator();
    coordinator.editorChanged('A', true);
    coordinator.pointerDownOnTitle();
    coordinator.editorChanged('A', false);
    assert.equal(coordinator.shouldOpenRow(), false);
    coordinator.pointerDownOnTitle();
    assert.equal(coordinator.shouldOpenRow(), true);
});

test('failed save keeps editing and blocks row navigation', () => {
    const coordinator = createSummaryEditCoordinator();
    coordinator.editorChanged('A', true);
    assert.equal(coordinator.shouldOpenRow(), false);
    coordinator.editorChanged('A', false);
    assert.equal(coordinator.shouldOpenRow(), true);
});

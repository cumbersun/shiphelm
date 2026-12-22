import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const panelSource = readFileSync(new URL('./WorkItemExecutionDescriptionPanel.tsx', import.meta.url), 'utf8');
const viewSource = readFileSync(new URL('./WorkItemExecutionViewV5.tsx', import.meta.url), 'utf8');

test('task detail description is initialized from the work item, not the requirement', () => {
    assert.match(panelSource, /useState\(workItem\.description \?\? ''\)/);
    assert.match(panelSource, /setDraft\(workItem\.description \?\? ''\)/);
    assert.doesNotMatch(panelSource, /setDraft\(requirement\.description/);
    assert.match(viewSource, /<WorkItemExecutionDescriptionPanel\s+requirement=\{requirement\}\s+workItem=\{workItem\}/);
});

test('editing task description updates the work item without patching the requirement', () => {
    assert.match(panelSource, /usePatchWorkItemMutation\(\)/);
    assert.match(panelSource, /patchWorkItem\.mutate\(\{\s*id: workItem\.id,\s*patch: \{ description: draft \}/);
    assert.doesNotMatch(panelSource, /onPatchRequirement\?\.\(\{ description: draft \}\)/);
});

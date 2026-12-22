import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
const apiSource = readFileSync(new URL('../../api/workbenchApi.ts', import.meta.url), 'utf8');

test('keeps the existing workbench query endpoint and condition contract', () => {
    assert.match(apiSource, /ConditionField[\s\S]*?'relatedRequirement'/);
    assert.match(apiSource, /request\.post<WorkItemsQueryResponse>\('\/api\/workbench\/work-items\/query', query\)/);
    assert.doesNotMatch(apiSource, /searchQueryPlatform|entity:\s*'work_item'/);
});

test('exports Pagination from ui index', () => {
    const uiIndexSource = readFileSync(new URL('../../ui/index.ts', import.meta.url), 'utf8');
    assert.match(uiIndexSource, /export \* from '\.\/Pagination';/);
});

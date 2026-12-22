/**
 * @file src/views/project-space/bugs/retrospective/retrospectiveSelectLayout.test.ts
 * @module bugs/retrospective
 * @description 抽离复盘字段组件后的既有下拉排版约束。
 * @owner Steve-Tools-FE
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const directory = path.dirname(fileURLToPath(import.meta.url));
const source = ['RetrospectiveFieldRows.tsx', 'RetrospectiveReviewersRow.tsx']
    .map((file) => readFileSync(path.join(directory, file), 'utf8')).join('\n');

test('下拉行展示态锁 32px，hover 预留下拉箭头，编辑态同样 h-8', () => {
    assert.match(source, /SELECT_VALUE_CLASS = 'group\/retro-select flex h-8 /);
    assert.doesNotMatch(source, /SELECT_VALUE_CLASS = '[^']*py-\[7px\]/);
    assert.match(source, /data-testid="retrospective-select-chevron"/);
    assert.match(source, /group-hover\/retro-select:opacity-100/);
    assert.match(source, /className="flex h-8 min-w-0 flex-1 items-center"/);
    assert.match(source, /SELECT_VALUE_INTERACTIVE_CLASS} w-full border-0/);
    assert.match(source, /flex-nowrap items-center gap-2 overflow-hidden/);
});

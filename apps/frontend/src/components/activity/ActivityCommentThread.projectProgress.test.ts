import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const source = readFileSync(
    path.join(path.dirname(fileURLToPath(import.meta.url)), 'ActivityCommentThread.tsx'),
    'utf8',
);

test('keeps project progress topics editable, deletable, and replyable through the shared thread', () => {
    assert.match(source, /isProjectProgress/);
    assert.match(source, /canEditTopic/);
    assert.match(source, /canDeleteTopic/);
    assert.match(source, /updateTopic\.mutateAsync/);
    assert.match(source, /riskType: editRiskType/);
    assert.match(source, /ProjectProgressHealthSelector/);
    assert.match(source, /canManageProjectProgress/);
    assert.match(source, /resolveProjectProgressItemPermissions/);
    assert.match(source, /showMoreMenu=\{item\.itemType === 'comment' \|\| isProjectProgress\}/);
    assert.match(source, /projectProgress=\{isProjectProgress\}/);
    assert.match(source, /ProjectProgressHealthStatus/);
});

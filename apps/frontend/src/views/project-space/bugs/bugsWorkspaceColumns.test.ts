import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const bugWorkspaceSource = readFileSync(new URL('./BugsWorkspace.tsx', import.meta.url), 'utf8');

test('keeps built-in bug list schema defaults stable', () => {
    assert.match(bugWorkspaceSource, /BUG_DEFAULT_HIDDEN_COLUMNS/);
    assert.match(bugWorkspaceSource, /resolveBugListSchemaColumns/);
    assert.match(bugWorkspaceSource, /ensureBugUpdatedAtColumnVisible/);
});
test('renders the navigation BUG icon before each bug title', () => {
    assert.match(
        bugWorkspaceSource,
        /key: 'title',[\s\S]*?SidebarMenuItemIcon itemKey="\/project-space\/bugs"[\s\S]*?\{record\.title\}/,
    );
});
test('exposes the bug ID column to column config instead of force-hiding it', () => {
    assert.match(bugWorkspaceSource, /key: 'bugNo', label: 'ID'/);
    assert.match(bugWorkspaceSource, /BUG_COLUMN_DISPLAY_ORDER = \['bugNo', 'title'/);
    assert.doesNotMatch(bugWorkspaceSource, /visibleKeys\.delete\(bugNoKey\)/);
});
test('uses the renamed bug column headers from REQ-4550', () => {
    for (const [key, label] of [['title', '标题'], ['status', '状态'], ['severity', '等级'], ['clientType', '所属端']]) {
        assert.match(bugWorkspaceSource, new RegExp(`key: '${key}', label: '${label}'`));
    }
});

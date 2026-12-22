import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./AgentManagementPage.tsx', import.meta.url), 'utf8');

test('agent detail drawer ignores outside close while edit dialog is open', () => {
    assert.match(source, /const handleDrawerOpenChange = \(open: boolean\) => \{/);
    assert.match(source, /if \(editingAgent\) return;/);
    assert.match(source, /<RightDrawer open=\{drawerOpen\} onOpenChange=\{handleDrawerOpenChange\}/);
});

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const taskPanelSource = readFileSync(new URL('./TaskManagementPanelV5.tsx', import.meta.url), 'utf8');
const sidebarSource = readFileSync(new URL('./RequirementDetailSidebarV5.tsx', import.meta.url), 'utf8');
const workItemSidebarSource = readFileSync(new URL('./work-item-execution-v5/WorkItemExecutionSidebarV5.tsx', import.meta.url), 'utf8');

test('security acceptance confirmation keeps its choice inline and supports detailed input', () => {
    assert.match(taskPanelSource, /flex flex-wrap items-center gap-x-5 gap-y-2 text-\[14px\]/);
    assert.match(taskPanelSource, /是否需要安全验收 <span/);
    assert.match(taskPanelSource, /填写测试地址、账号、仓库分支、接口文档等验收所需信息/);
    assert.match(taskPanelSource, /minRows=\{5\} resize="vertical"/);
});

test('security acceptance uses the shared explicit-save text property and preserves visibility rules', () => {
    assert.match(sidebarSource, /if \(!hasSecurityAcceptanceTag\) return null/);
    assert.match(sidebarSource, /<SidebarMultilineTextField/);
    assert.match(sidebarSource, /readOnly=\{readOnly \|\| !persistPatch\}/);
    assert.match(sidebarSource, /securityAcceptanceInfo: value/);
});

test('task detail status completion requires confirmation before patching the work item', () => {
    assert.match(workItemSidebarSource, /if \(status === 'completed' && workItem\.status !== 'completed'\)/);
    assert.match(workItemSidebarSource, /setConfirmCompleteOpen\(true\)/);
    assert.match(workItemSidebarSource, /<RequirementConfirmDialogV5/);
    assert.match(workItemSidebarSource, /title="确认完成任务"/);
    assert.match(workItemSidebarSource, /onConfirm=\{\(\) => void patchStatus\('completed'\)\}/);
});

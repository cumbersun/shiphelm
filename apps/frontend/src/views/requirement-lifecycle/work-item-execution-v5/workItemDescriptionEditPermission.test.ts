import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const viewSource = readFileSync(new URL('./WorkItemExecutionViewV5.tsx', import.meta.url), 'utf8');
const panelSource = readFileSync(new URL('./WorkItemExecutionDescriptionPanel.tsx', import.meta.url), 'utf8');

test('a completed task stays fully operable except for its status', () => {
    // 「任务已完成」不再锁描述、附件、产出文档和右侧属性：改个错别字、补个附件
    // 不该要求先把任务退回进行中。状态字段另有 statusEditable 把关。
    const reason = viewSource.slice(
        viewSource.indexOf('const readOnlyReason ='),
        viewSource.indexOf('const readOnlyReason =') + 400,
    );
    assert.ok(reason.length > 0);
    assert.doesNotMatch(reason, /isTaskCompleted/);
    // 评审任务 / 需求终止 / 非责任人这三档照旧锁住
    assert.match(reason, /reviewReadOnly/);
    assert.match(reason, /requirementTerminated/);
    assert.match(reason, /workItemAssigneeMatch/);
});

test('uploading is allowed on a completed task too', () => {
    const upload = viewSource.slice(
        viewSource.indexOf('const uploadDisabledReason ='),
        viewSource.indexOf('const canUploadArtifact =') + 200,
    );
    assert.ok(upload.length > 0);
    assert.doesNotMatch(upload, /isTaskCompleted/);
});

test('the description panel no longer needs a permission of its own', () => {
    // 通用只读已经放开，描述专属那份判定失去意义——留着只会多一条容易写错的分叉
    // （上一版就在这里用 ?? 回退把放开又吃了回去）
    assert.doesNotMatch(panelSource, /descriptionReadOnly/);
    assert.match(panelSource, /const panelReadOnly = Boolean\(readOnlyReason\) \|\| requirementTerminated;/);
    assert.doesNotMatch(viewSource, /descriptionReadOnlyReason/);
});

test('status editing keeps its own stricter rule', () => {
    // 完成需求中的已完成任务仍冻结；未完成任务的可操作性由交互回归用例覆盖。
    assert.match(viewSource, /const statusEditable = Boolean\(workItem\) && !reviewReadOnly && workItemAssigneeMatch && !requirementTerminated && !taskStatusFrozen;/);
});

test('execution stays locked on a completed task', () => {
    // 本地工具（任务执行入口）照旧按已完成禁用
    assert.match(viewSource, /disabledReason=\{reviewReadOnly[\s\S]{0,140}isTaskCompleted/);
});

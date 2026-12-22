import assert from 'node:assert/strict';
import test from 'node:test';
import {
    BUG_SEVERITY_CODE,
    BUG_STATUS_LABELS,
    parseEntityClientTypes,
    resolveClientTypeLabels,
    resolveEntityPriorityMeta,
    resolveProjectStatusTone,
    resolveRequirementQueryViewStatusMeta,
    resolveRequirementNodeStatusMeta,
    resolveTaskStatusMeta,
} from './entityListTagModel';

test('parseEntityClientTypes supports arrays and comma-separated strings', () => {
    assert.deepEqual(parseEntityClientTypes(['web', 'ios']), ['web', 'ios']);
    assert.deepEqual(parseEntityClientTypes('web,ios'), ['web', 'ios']);
    assert.deepEqual(parseEntityClientTypes('web、ios'), ['web', 'ios']);
    assert.deepEqual(parseEntityClientTypes(''), []);
});

test('resolveClientTypeLabels uses dictionary labels when available', () => {
    assert.deepEqual(
        resolveClientTypeLabels(['web', 'ios'], { web: 'Web端', ios: 'iOS端' }),
        ['Web端', 'iOS端'],
    );
});

test('bug status and severity mappings stay aligned with bug list tags', () => {
    assert.equal(BUG_STATUS_LABELS.handling.label, '处理中');
    assert.equal(BUG_STATUS_LABELS.handling.tone, 'success');
    assert.equal(BUG_SEVERITY_CODE.blocker, 'P0');
    assert.equal(BUG_SEVERITY_CODE.major, 'P2');
});

test('entity priority and project status tones stay aligned with list pages', () => {
    assert.equal(resolveEntityPriorityMeta('P1')?.label, 'P1');
    assert.equal(resolveProjectStatusTone('in_progress'), 'success');
    assert.equal(resolveProjectStatusTone('planning'), 'warning');
});

test('task status tags use the shared entity status vocabulary', () => {
    assert.deepEqual(resolveTaskStatusMeta('pending'), { label: '待处理', tone: 'warning' });
    assert.deepEqual(resolveTaskStatusMeta('in_progress'), { label: '处理中', tone: 'success' });
    assert.deepEqual(resolveTaskStatusMeta('completed'), { label: '已完成', tone: 'muted' });
});

test('requirement status tag prefers lifecycle labels for completed rows', () => {
    assert.deepEqual(
        resolveRequirementQueryViewStatusMeta('验收中', '验收中', 'completed'),
        { label: '已完成', tone: 'muted' },
    );
});

test('requirement node status uses the requirement status text and shared tones', () => {
    assert.deepEqual(resolveRequirementNodeStatusMeta('in_progress', '需求设计'), { label: '需求设计', tone: 'success' });
    assert.deepEqual(resolveRequirementNodeStatusMeta('in_progress', '预发测试中'), { label: '预发测试中', tone: 'success' });
    assert.deepEqual(resolveRequirementNodeStatusMeta('completed', '需求设计'), { label: '已完成', tone: 'muted' });
});


test('query view node labels share the management tone while preserving terminal states', () => {
    for (const label of ['设计中', '开发联调', '测试验证']) {
        assert.deepEqual(resolveRequirementQueryViewStatusMeta(label, label, 'in_progress'), resolveRequirementNodeStatusMeta('in_progress', label));
    }
    assert.deepEqual(resolveRequirementQueryViewStatusMeta('设计中', '设计中', 'terminated'), { label: '已终止', tone: 'muted' });
    assert.equal(resolveRequirementQueryViewStatusMeta('', '-'), null);
});

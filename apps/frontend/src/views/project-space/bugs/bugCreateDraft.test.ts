import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isBugCreateDraftSnapshot,
    toBugCreateDraftSnapshot,
    toBugDraftOptionRecord,
} from './bugCreateDraft.js';

const assigneeOptions = [
    { value: 'u-1', label: '张三 (zhangsan)', avatarUrl: 'a.png' },
    { value: 'u-2', label: '李四 (lisi)' },
];

test('keeps display info only for the users actually selected', () => {
    const snapshot = toBugCreateDraftSnapshot(
        { assigneeUserIds: ['u-1'] },
        { assigneeOptions },
    );
    assert.deepEqual(snapshot.assigneeOptions, [
        { value: 'u-1', label: '张三 (zhangsan)', avatarUrl: 'a.png' },
    ]);
    assert.equal(snapshot.requirementOptions, undefined);
});

test('skips placeholder options whose label is just the id', () => {
    // 选项没查到时兜底成 {value, label: value}，存下来毫无意义
    const snapshot = toBugCreateDraftSnapshot(
        { assigneeUserIds: ['u-9'] },
        { assigneeOptions: [{ value: 'u-9', label: 'u-9' }] },
    );
    assert.equal(snapshot.assigneeOptions, undefined);
});

test('keeps the linked requirement label', () => {
    const snapshot = toBugCreateDraftSnapshot(
        { requirementId: 'req-1' },
        { requirementOptions: [
            { value: 'req-1', label: 'R-100 登录改版' },
            { value: 'req-2', label: 'R-101 其他需求' },
        ] },
    );
    assert.deepEqual(snapshot.requirementOptions, [{ value: 'req-1', label: 'R-100 登录改版' }]);
});

test('snapshot validation rejects the old flat shape and malformed records', () => {
    assert.equal(isBugCreateDraftSnapshot({ values: { title: 'x' } }), true);
    assert.equal(isBugCreateDraftSnapshot({ title: 'x' }), false, '旧的扁平草稿要被判废而不是照单恢复');
    assert.equal(isBugCreateDraftSnapshot({ values: {}, assigneeOptions: 'nope' }), false);
    assert.equal(isBugCreateDraftSnapshot(null), false);
});

test('option record drops malformed entries', () => {
    assert.deepEqual(
        toBugDraftOptionRecord([
            { value: 'u-1', label: '张三' },
            { value: 'u-2' } as never,
            null as never,
        ]),
        { 'u-1': { value: 'u-1', label: '张三' } },
    );
    assert.deepEqual(toBugDraftOptionRecord(undefined), {});
});

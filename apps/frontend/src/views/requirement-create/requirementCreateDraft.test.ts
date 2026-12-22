import assert from 'node:assert/strict';
import test from 'node:test';
import dayjs from 'dayjs';
import {
    collectRequirementDraftUserIds,
    fromRequirementCreateDraftSnapshot,
    isRequirementCreateDraftRestorable,
    isRequirementCreateDraftSnapshot,
    toRequirementCreateDraftSnapshot,
} from './requirementCreateDraft.js';
import { REQUIREMENT_DESCRIPTION_TEMPLATE } from './requirementDescriptionTemplate.js';

test('snapshot keeps whitelisted fields and drops everything else', () => {
    const snapshot = toRequirementCreateDraftSnapshot({
        title: '登录改版',
        description: '<p>正文</p>',
        priority: 'P1',
        spaceId: 'space-1',
        attachments: [{ file: {} }],
        unknownField: 'x',
    });
    assert.deepEqual(snapshot.values, {
        title: '登录改版',
        description: '<p>正文</p>',
        priority: 'P1',
    });
});

test('dayjs date round trips through a plain string', () => {
    const snapshot = toRequirementCreateDraftSnapshot({ date: dayjs('2026-08-28') });
    assert.equal(snapshot.values.date, '2026-08-28');

    const restored = fromRequirementCreateDraftSnapshot(snapshot);
    assert.equal(dayjs.isDayjs(restored.values.date), true);
    assert.equal((restored.values.date as dayjs.Dayjs).format('YYYY-MM-DD'), '2026-08-28');
});

test('invalid dates are dropped instead of restoring an unusable value', () => {
    assert.equal(toRequirementCreateDraftSnapshot({ date: 'not-a-date' }).values.date, undefined);
    const restored = fromRequirementCreateDraftSnapshot({ values: { date: 'not-a-date' } });
    assert.equal('date' in restored.values, false);
});

test('participant roles travel with the draft', () => {
    const roles = [{ role: 'pd', required: true }];
    const snapshot = toRequirementCreateDraftSnapshot({ title: 'x' }, roles);
    assert.deepEqual(fromRequirementCreateDraftSnapshot(snapshot).participantRoles, roles);
});

test('snapshot validation rejects malformed records', () => {
    assert.equal(isRequirementCreateDraftSnapshot({ values: { title: 'x' } }), true);
    assert.equal(isRequirementCreateDraftSnapshot({ values: [] }), false);
    assert.equal(isRequirementCreateDraftSnapshot({ values: {}, participantRoles: 'nope' }), false);
    assert.equal(isRequirementCreateDraftSnapshot(null), false);
});

test('keeps display info for selected users so they do not restore as raw ids', () => {
    const snapshot = toRequirementCreateDraftSnapshot(
        {
            participants: { PD: ['u-1'], QA: [] },
            watcherIds: ['u-2'],
        },
        [{ role: 'PD', required: true }],
        [
            { value: 'u-1', label: '张三', avatarUrl: 'a.png' },
            { value: 'u-2', label: '李四' },
            { value: 'u-3', label: '没被选中的人' },
        ],
    );
    assert.deepEqual(snapshot.userOptions, [
        { value: 'u-1', label: '张三', avatarUrl: 'a.png' },
        { value: 'u-2', label: '李四' },
    ]);
});

test('collects participant and watcher ids together', () => {
    assert.deepEqual(
        collectRequirementDraftUserIds({
            participants: { PD: ['u-1'], FE: ['u-2', ''] },
            watcherIds: ['u-3', 'u-1'],
        }).sort(),
        ['u-1', 'u-2', 'u-3'],
    );
    assert.deepEqual(collectRequirementDraftUserIds({}), []);
});

test('restores a role row for every participant group that has members', () => {
    const restored = fromRequirementCreateDraftSnapshot({
        values: { participants: { PD: ['u-1'], FE: ['u-2'], QA: [] } },
        participantRoles: [{ role: 'PD', required: true }],
    });
    assert.deepEqual(restored.participantRoles, [
        { role: 'PD', required: true },
        { role: 'FE', required: false },
    ]);
});

test('drops malformed user options on restore', () => {
    const restored = fromRequirementCreateDraftSnapshot({
        values: {},
        userOptions: [
            { value: 'u-1', label: '张三' },
            { value: 'u-2' } as never,
            null as never,
        ],
    });
    assert.deepEqual(restored.userOptions, [{ value: 'u-1', label: '张三' }]);
});

test('keeps titles for the selected related requirements', () => {
    const snapshot = toRequirementCreateDraftSnapshot(
        { relatedRequirementIds: ['req-1', 'req-3'] },
        undefined,
        undefined,
        [
            { value: 'req-1', label: 'REQ-100 登录改版' },
            { value: 'req-2', label: 'REQ-101 别的需求' },
            // 兜底项：查不到标题时 label 就是 id，存了也没用
            { value: 'req-3', label: 'req-3' },
        ],
    );
    assert.deepEqual(snapshot.relatedRequirementOptions, [{ value: 'req-1', label: 'REQ-100 登录改版' }]);
});

test('drops malformed related requirement options on restore', () => {
    const restored = fromRequirementCreateDraftSnapshot({
        values: {},
        relatedRequirementOptions: [
            { value: 'req-1', label: 'REQ-100' },
            { value: 'req-2' } as never,
        ],
    });
    assert.deepEqual(restored.relatedRequirementOptions, [{ value: 'req-1', label: 'REQ-100' }]);
});

test('草稿只填了标题或描述之外的字段时不参与恢复', () => {
    const baseline = { title: '', description: '', priority: 'P1' };

    // 标题有值 → 值得恢复
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, title: '新需求' }, baseline),
        true,
    );
    // 描述有值 → 同样值得恢复（纯图片也算有内容）
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, description: '<p>正文</p>' }, baseline),
        true,
    );
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, description: '<p><img src="x.png" /></p>' }, baseline),
        true,
    );

    // 只选了业务线/迭代这类字段，标题描述都空 → 不恢复，走默认值那一档
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, leadBusinessId: 'b-1', iterationId: 'i-1' }, baseline),
        false,
    );
    // 富文本的空标记不算内容
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, title: '  ', description: '<p><br></p>' }, baseline),
        false,
    );
    // 与基线完全一致 → 本来就不该恢复（原有行为）
    assert.equal(isRequirementCreateDraftRestorable({ ...baseline }, baseline), false);
});

test('未改动的描述模板不算填过内容', () => {
    const baseline = { title: '', description: REQUIREMENT_DESCRIPTION_TEMPLATE, priority: 'P1' };

    // 描述还是预填的模板、标题也空 → 只选了别的字段不值得恢复
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, leadBusinessId: 'b-1' }, baseline),
        false,
    );
    // 在模板里补了内容 → 恢复
    assert.equal(
        isRequirementCreateDraftRestorable(
            { ...baseline, description: `${REQUIREMENT_DESCRIPTION_TEMPLATE}<p>补充背景</p>` },
            baseline,
        ),
        true,
    );
    // 标题填了 → 照旧恢复
    assert.equal(
        isRequirementCreateDraftRestorable({ ...baseline, title: '新需求' }, baseline),
        true,
    );
});

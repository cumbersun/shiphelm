import { test } from 'node:test';
import assert from 'node:assert/strict';
import { getCaseImportTargetErrors } from './caseImportTarget';

test('已有集合：未选集合时报在目标集合上，选了即通过', () => {
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'existing', targetSetId: '', newSetName: '', newSetBusinessId: '', catalogType: 'BASELINE' }),
        { targetSetId: 'caseManagement.import.targetRequired' },
    );
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'existing', targetSetId: 'set-1', newSetName: '', newSetBusinessId: '', catalogType: 'BASELINE' }),
        {},
    );
});

test('新建集合：填了名称但没有业务线时只报业务线，而不是「目标集合或新集合名称」', () => {
    // 回归：列表筛选「全部业务线」时向导拿不到业务线，原先误报 targetRequired。
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'new', targetSetId: '', newSetName: 'K 线入口用例', newSetBusinessId: '', catalogType: 'BASELINE' }),
        { newSetBusinessId: 'caseManagement.create.businessRequired' },
    );
});

test('新建集合：名称为空（含纯空白）报在名称上', () => {
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'new', targetSetId: '', newSetName: '   ', newSetBusinessId: 'biz-1', catalogType: 'BASELINE' }),
        { newSetName: 'caseManagement.import.targetRequired' },
    );
});

test('新建需求用例集必须关联需求；基线用例集不需要', () => {
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'new', targetSetId: '', newSetName: 'n', newSetBusinessId: 'biz-1', catalogType: 'REQUIREMENT' }),
        { newSetRequirement: 'caseManagement.create.requirementRequired' },
    );
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'new', targetSetId: '', newSetName: 'n', newSetBusinessId: 'biz-1', catalogType: 'REQUIREMENT', newSetRequirementId: 'req-1' }),
        {},
    );
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'new', targetSetId: '', newSetName: 'n', newSetBusinessId: 'biz-1', catalogType: 'BASELINE' }),
        {},
    );
});

test('新建集合：多个字段同时缺失时一次全报出来', () => {
    assert.deepEqual(
        getCaseImportTargetErrors({ targetMode: 'new', targetSetId: '', newSetName: '', newSetBusinessId: '', catalogType: 'REQUIREMENT' }),
        {
            newSetName: 'caseManagement.import.targetRequired',
            newSetBusinessId: 'caseManagement.create.businessRequired',
            newSetRequirement: 'caseManagement.create.requirementRequired',
        },
    );
});

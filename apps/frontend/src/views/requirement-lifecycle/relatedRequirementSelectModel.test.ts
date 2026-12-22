import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildRelatedRequirementDetailPath,
    formatRelatedRequirementOptionLabel,
    isRelatedRequirementSearchOptionVisible,
    mergeRelatedRequirementOptions,
    toRelatedRequirementOption,
} from './relatedRequirementSelectModel';

test('formats related requirement option labels with number and title', () => {
    assert.equal(formatRelatedRequirementOptionLabel({ title: '登录优化' }), '登录优化');
    assert.equal(
        formatRelatedRequirementOptionLabel({ title: '登录优化', requirementNo: 'REQ-001' }),
        'REQ-001 登录优化',
    );
});

test('keeps selected related requirement options when search results change', () => {
    assert.deepEqual(
        mergeRelatedRequirementOptions(
            [{ value: 'req-1', label: '已选需求' }],
            [{ value: 'req-2', label: '搜索命中' }, { value: 'req-1', label: '已选需求（搜索）' }],
        ),
        [
            { value: 'req-1', label: '已选需求' },
            { value: 'req-2', label: '搜索命中' },
        ],
    );
});

test('keeps selected related requirements at the top until a search keyword is entered', () => {
    const selected = { value: 'req-1', label: 'REQ-001 登录优化' };
    const searched = { value: 'req-2', label: 'REQ-002 支付改造' };
    assert.equal(isRelatedRequirementSearchOptionVisible('', selected), true);
    assert.equal(isRelatedRequirementSearchOptionVisible('   ', searched), true);
    assert.equal(isRelatedRequirementSearchOptionVisible('支付', selected), false);
    assert.equal(isRelatedRequirementSearchOptionVisible('支付', searched), true);
    assert.equal(isRelatedRequirementSearchOptionVisible('无匹配', selected), false);
    assert.equal(isRelatedRequirementSearchOptionVisible('无匹配', searched), false);
});

test('maps related requirement search hits into select options', () => {
    assert.deepEqual(
        toRelatedRequirementOption({
            id: 'req-1',
            title: '登录优化',
            requirementNo: 'REQ-001',
        }),
        { value: 'req-1', label: 'REQ-001 登录优化' },
    );
});

test('opens related requirements on the same detail route family', () => {
    assert.equal(
        buildRelatedRequirementDetailPath('req-2', '/board/req-1', '?spaceId=space-1'),
        '/board/req-2?spaceId=space-1',
    );
    assert.equal(
        buildRelatedRequirementDetailPath('req-2', '/project-space/requirements/req-1', '?spaceId=space-1'),
        '/project-space/requirements/req-2?spaceId=space-1',
    );
});

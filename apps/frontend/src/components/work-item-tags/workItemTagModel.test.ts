import assert from 'node:assert/strict';
import test from 'node:test';
import type { WorkItemTag } from '@/types/tag';
import {
    countCustomTags,
    findTagByName,
    getTagNameValidationError,
    normalizeTagDisplayName,
    shouldShowTagAddButton,
    tagNameLookupKey,
} from './workItemTagModel';

function tag(id: string, name: string, kind: WorkItemTag['kind']): WorkItemTag {
    return { id, name, kind, createdAt: 1, updatedAt: 1 };
}

test('preserves display spelling while matching names without case sensitivity', () => {
    assert.equal(normalizeTagDisplayName('  BUG  '), 'BUG');
    assert.equal(tagNameLookupKey('  BUG  '), 'bug');
    assert.equal(findTagByName([tag('1', 'BUG', 'CUSTOM')], 'bug')?.id, '1');
});

test('validates 10 Han or mixed characters and 20 non-Han characters', () => {
    for (const name of ['一二三四五六', '一二三四五六七八九十', 'abcdefghijk', 'abcdefghijklmnopqrst', '中文abcdefgh', '  一二三四五六七八九十  ']) {
        assert.equal(getTagNameValidationError(name), null, name);
    }
    for (const name of ['一二三四五六七八九十一', '中文abcdefghi']) {
        assert.equal(getTagNameValidationError(name), '含中文的标签最多 10 个字符', name);
    }
    assert.equal(getTagNameValidationError('abcdefghijklmnopqrstu'), '标签最多 20 个字符');
    assert.equal(getTagNameValidationError('   '), '请输入标签名称');
});

test('counts only custom tags toward the ten-tag limit', () => {
    const custom = Array.from({ length: 10 }, (_, index) => tag(`c${index + 1}`, `自定义${index + 1}`, 'CUSTOM'));
    const tags = [
        tag('s1', '系统一', 'SYSTEM'),
        tag('s2', '系统二', 'SYSTEM'),
        ...custom.slice(0, 3),
    ];
    assert.equal(countCustomTags(tags), 3);
    assert.equal(shouldShowTagAddButton({
        tags,
        candidates: [...tags, tag('s3', '系统三', 'SYSTEM')],
        candidatesLoading: false,
    }), true);
    assert.equal(shouldShowTagAddButton({
        tags: [...custom, tag('s1', '系统一', 'SYSTEM')],
        candidates: [...custom, tag('s1', '系统一', 'SYSTEM'), tag('s3', '系统三', 'SYSTEM')],
        candidatesLoading: false,
    }), true);
});

test('hides add button at the custom limit only when no system tag remains', () => {
    const tags = [
        ...Array.from({ length: 10 }, (_, index) => tag(`c${index + 1}`, `自定义${index + 1}`, 'CUSTOM')),
        tag('s1', '系统一', 'SYSTEM'),
    ];
    assert.equal(shouldShowTagAddButton({ tags, candidates: tags, candidatesLoading: false }), false);
    assert.equal(shouldShowTagAddButton({ tags, candidates: tags, candidatesLoading: true }), true);
});

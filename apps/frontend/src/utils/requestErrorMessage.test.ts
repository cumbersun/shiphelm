import assert from 'node:assert/strict';
import test from 'node:test';
import { extractApiErrorMessage } from './apiErrorMessage.ts';

test('reads both regular and Transflow nested API error messages', () => {
    assert.equal(extractApiErrorMessage({ message: '普通错误' }, '请求失败'), '普通错误');
    assert.equal(
        extractApiErrorMessage({ error: { code: 'ORDER_ALREADY_LINKED', message: '翻译单已关联' } }, '请求失败'),
        '翻译单已关联',
    );
    assert.equal(extractApiErrorMessage({}, '请求失败'), '请求失败');
});

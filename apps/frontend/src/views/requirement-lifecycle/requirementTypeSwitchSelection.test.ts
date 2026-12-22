import assert from 'node:assert/strict';
import test from 'node:test';
import { findTypeSwitchSelectionCard, typeSwitchSelectionTitle } from './requirementTypeSwitchSelection.ts';

test('same-title nodes stay selected after a type switch', () => {
    for (const title of ['新建', '开发联调', '测试验证', '生产发布', '完成']) {
        assert.equal(typeSwitchSelectionTitle(title), title);
    }
});

test('regular-only nodes fall back to the agreed quick node', () => {
    assert.equal(typeSwitchSelectionTitle('需求设计'), '新建');
    assert.equal(typeSwitchSelectionTitle('需求外审'), '新建');
    assert.equal(typeSwitchSelectionTitle('评估排期'), '新建');
    assert.equal(typeSwitchSelectionTitle('预发验证'), '测试验证');
});

test('selection finds the fallback card and skips review cards', () => {
    const cards = [
        { id: 'review', title: '新建', isReview: true },
        { id: 'start', title: '新建' },
        { id: 'test', title: '测试验证' },
    ];
    assert.equal(findTypeSwitchSelectionCard(cards, '需求设计')?.id, 'start');
    assert.equal(findTypeSwitchSelectionCard(cards, '预发验证')?.id, 'test');
    assert.equal(findTypeSwitchSelectionCard(cards, '开发联调'), undefined);
});

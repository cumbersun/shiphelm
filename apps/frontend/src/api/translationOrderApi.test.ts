import assert from 'node:assert/strict';
import test from 'node:test';
import { mapTranslationOrderPage } from './translationOrderMapper.ts';

test('maps the documented C2 response into the translation panel model', () => {
    const result = mapTranslationOrderPage({
        items: [{
            orderId: '6a9166a454fc14444d5b7d8a',
            taskTitle: 'Codrive对接翻译平台',
            taskType: { code: 'ZH_EN', name: '中译英' },
            status: { code: '19', name: 'MCM待认领' },
            expectedDeadline: null,
            mcmOwner: { user_key: 'carol' },
            detailUrl: 'https://transflow.example.com/translation-tasks/tf_9001',
            createdAt: '2026-08-20T08:00:00Z',
        }],
        pagination: {
            page: 1,
            pageSize: 20,
            totalItems: 1,
            totalPages: 1,
            hasNext: false,
        },
    });

    assert.deepEqual(result.items[0], {
        translationOrderId: '6a9166a454fc14444d5b7d8a',
        taskName: 'Codrive对接翻译平台',
        taskType: { code: 'ZH_EN', label: '中译英' },
        status: { code: '19', label: 'MCM待认领' },
        expectedDeadline: null,
        mcmOwner: { id: 'carol', name: 'carol' },
        detailUrl: 'https://transflow.example.com/translation-tasks/tf_9001',
        createdAt: '2026-08-20T08:00:00Z',
    });
});

test('prefers an explicit MCM name and falls back to openId when user_key is absent', () => {
    const basePage = {
        pagination: { page: 1, pageSize: 20, totalItems: 1, totalPages: 1, hasNext: false },
    };
    const baseItem = {
        orderId: 'task-1',
        taskTitle: 'Task',
        taskType: { code: '1', name: '中译英' },
        status: { code: '3', name: '翻译中' },
        detailUrl: 'https://transflow.example.com/translation-tasks/task-1',
        createdAt: '2026-08-20T08:00:00Z',
    };

    assert.deepEqual(
        mapTranslationOrderPage({ ...basePage, items: [{ ...baseItem, mcmOwner: { user_key: 'u-1', name: 'Carol' } }] }).items[0]?.mcmOwner,
        { id: 'u-1', name: 'Carol' },
    );
    assert.deepEqual(
        mapTranslationOrderPage({ ...basePage, items: [{ ...baseItem, mcmOwner: { openId: 'ou-1' } }] }).items[0]?.mcmOwner,
        { id: 'ou-1', name: 'ou-1' },
    );
});

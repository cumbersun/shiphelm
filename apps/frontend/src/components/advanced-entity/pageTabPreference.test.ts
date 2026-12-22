import { afterEach, beforeEach, describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readPageTabPreference, savePageTabPreference } from '../../utils/pageTabPreference';

const pageKey = 'entity-view:requirements';
const storageKey = `codrive:page-tab:v1:${pageKey}`;

const originalWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
beforeEach(() => {
    const values = new Map<string, string>();
    Object.defineProperty(globalThis, 'window', { configurable: true, value: {
        localStorage: {
            getItem: (key: string) => values.get(key) ?? null,
            setItem: (key: string, value: string) => values.set(key, value),
        },
    } });
});
afterEach(() => {
    if (originalWindow) Object.defineProperty(globalThis, 'window', originalWindow);
    else Reflect.deleteProperty(globalThis, 'window');
});

describe('需求页签偏好', () => {
    it('只记录允许的页签，自定义视图不会覆盖已有页签', () => {
        const allowedTabs = ['system_all', 'system_mine'];
        savePageTabPreference(pageKey, 'system_all', allowedTabs);
        savePageTabPreference(pageKey, '7568758f-9ede-41b0-a7fe-2d112acfe101', allowedTabs);
        assert.equal(window.localStorage.getItem(storageKey), 'system_all');
        savePageTabPreference(pageKey, 'system_mine', allowedTabs);
        assert.equal(readPageTabPreference(pageKey, allowedTabs), 'system_mine');
    });

    it('没有历史页签时也不写入自定义视图', () => {
        savePageTabPreference(pageKey, '7568758f-9ede-41b0-a7fe-2d112acfe101', ['system_all']);
        assert.equal(window.localStorage.getItem(storageKey), null);
    });

    it('读取时忽略历史自定义视图缓存', () => {
        window.localStorage.setItem(storageKey, '7568758f-9ede-41b0-a7fe-2d112acfe101');
        assert.equal(readPageTabPreference(pageKey, ['system_all']), undefined);
    });

    it('其他页面未设置允许值时保留原有保存行为', () => {
        savePageTabPreference('other-page', 'overview');
        assert.equal(readPageTabPreference('other-page'), 'overview');
    });
});

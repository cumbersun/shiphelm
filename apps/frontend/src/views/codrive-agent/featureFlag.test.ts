import assert from 'node:assert/strict';
import test from 'node:test';
import { getLimenCreateSource, LIMEN_CREATE_SOURCE_PREFIX } from './featureFlag';

// hotfix/20260904-abee-assistant-isolation：入口 → create_source 的映射是服务端过滤的依据，
// 值一旦变了，之前打过标的会话就会从列表里消失，所以把两个已知入口的取值钉死。

test('getLimenCreateSource：两个已知入口映射到固定取值', () => {
    assert.equal(getLimenCreateSource('floating'), 'codrive-abee-floating');
    assert.equal(getLimenCreateSource('activity'), 'codrive-abee-activity');
});

test('getLimenCreateSource：不同入口的取值互不相同（否则两层隔离退化成一层）', () => {
    assert.notEqual(getLimenCreateSource('floating'), getLimenCreateSource('activity'));
});

test('getLimenCreateSource：统一前缀，便于在 limen 侧一眼认出是 Codrive Abee 的会话', () => {
    assert.equal(LIMEN_CREATE_SOURCE_PREFIX, 'codrive-abee-');
    assert.ok(getLimenCreateSource('floating').startsWith(LIMEN_CREATE_SOURCE_PREFIX));
    assert.ok(getLimenCreateSource('activity').startsWith(LIMEN_CREATE_SOURCE_PREFIX));
});

test('getLimenCreateSource：入口值首尾空白不进 create_source', () => {
    assert.equal(getLimenCreateSource(' floating '), 'codrive-abee-floating');
});

test('getLimenCreateSource：开放字符串入口照样能映射（将来新入口零改动接入）', () => {
    assert.equal(getLimenCreateSource('workbench'), 'codrive-abee-workbench');
});

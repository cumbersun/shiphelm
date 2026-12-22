/**
 * @file src/components/advanced-entity/viewMemberModel.test.ts
 * @module query-views
 * @description 成员、团队身份与读写权限请求合约测试。
 * @owner hankin
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import { buildViewMemberPayload, viewMemberFromKey, viewMemberKey } from './viewMemberModel';
test('group IDs never enter user IDs and group editors retain read access', () => {
    const members = [viewMemberFromKey('user', 'editor'), viewMemberFromKey('group:team', 'viewer'), viewMemberFromKey('group:editors', 'editor')];
    assert.equal(viewMemberKey(members[1]), 'group:team');
    assert.deepEqual(buildViewMemberPayload(members, 'specified'), { readUserIds: ['user'], writeUserIds: ['user'], readGroupIds: ['team', 'editors'], writeGroupIds: ['editors'] });
    assert.deepEqual(buildViewMemberPayload([], 'specified').readGroupIds, []);
});

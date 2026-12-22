import assert from 'node:assert/strict';
import test from 'node:test';
import { normalizeAgentEntityList } from './normalizeAgentEntityList';

// T101（插队bug：Abee 消息里的任务跳转链接点击报错"不存在/已删除"）：work_item 之前完全
// 不在白名单里，这里钉死"放开后能正确通过校验"以及"缺锚点时宁可整条丢弃"两条分支。

test('accepts a work_item entry with both requirement_id and node_code anchors', () => {
    const result = normalizeAgentEntityList([
        {
            type: 'work_item',
            id: 'wi-1',
            title: '补充单元测试',
            subtitle: 'in_progress',
            route_key: 'requirement_node_tasks',
            params: { requirement_id: 'req-1', node_code: 'design_3' },
        },
    ]);
    assert.deepEqual(result, [
        {
            type: 'work_item',
            id: 'wi-1',
            title: '补充单元测试',
            subtitle: 'in_progress',
            routeKey: 'requirement_node_tasks',
            params: { requirement_id: 'req-1', node_code: 'design_3' },
        },
    ]);
});

test('drops a work_item entry missing node_code (cannot build the jump path)', () => {
    const result = normalizeAgentEntityList([
        {
            type: 'work_item',
            id: 'wi-2',
            title: '缺锚点的任务',
            route_key: 'requirement_node_tasks',
            params: { requirement_id: 'req-1' },
        },
    ]);
    assert.deepEqual(result, []);
});

test('drops a work_item entry missing requirement_id (cannot build the jump path)', () => {
    const result = normalizeAgentEntityList([
        {
            type: 'work_item',
            id: 'wi-3',
            title: '缺需求的任务',
            route_key: 'requirement_node_tasks',
            params: { node_code: 'design_3' },
        },
    ]);
    assert.deepEqual(result, []);
});

test('rejects a work_item entry paired with the wrong route_key (defense in depth)', () => {
    const result = normalizeAgentEntityList([
        {
            type: 'work_item',
            id: 'wi-4',
            title: '路由不匹配的任务',
            route_key: 'bug_detail',
            params: { requirement_id: 'req-1', node_code: 'design_3' },
        },
    ]);
    assert.deepEqual(result, []);
});

test('requirement/bug entries still pass through unaffected (no regression)', () => {
    const result = normalizeAgentEntityList([
        { type: 'requirement', id: 'req-1', title: '支付链路改造', route_key: 'requirement_detail' },
        { type: 'bug', id: 'bug-1', title: '登录失败', route_key: 'bug_detail' },
    ]);
    assert.deepEqual(result, [
        { type: 'requirement', id: 'req-1', title: '支付链路改造', routeKey: 'requirement_detail' },
        { type: 'bug', id: 'bug-1', title: '登录失败', routeKey: 'bug_detail' },
    ]);
});

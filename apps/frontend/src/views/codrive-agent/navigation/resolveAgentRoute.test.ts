import assert from 'node:assert/strict';
import test from 'node:test';
import {
    formatBoundContextLabel,
    isWhitelistedRouteKey,
    resolveAgentRoute,
} from './resolveAgentRoute';

test('whitelist includes requirement_detail', () => {
    assert.equal(isWhitelistedRouteKey('requirement_detail'), true);
    assert.equal(isWhitelistedRouteKey('admin_debug'), false);
});

test('resolve requirement_detail from target.id', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_detail',
        target: { type: 'requirement', id: 'REQ-MOCK-NEW', title: '新建' },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(r.path, '/project-space/requirements-v2?requirementId=REQ-MOCK-NEW');
    }
});

test('resolve requirement_detail from params.requirement_id', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_detail',
        params: { requirement_id: 'REQ-A' },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(r.path, '/project-space/requirements-v2?requirementId=REQ-A');
    }
});

test('resolve requirement_detail carries space_id when present', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_detail',
        params: { requirement_id: 'REQ-A', space_id: 'SPACE-1' },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(r.path, '/project-space/requirements-v2?requirementId=REQ-A&spaceId=SPACE-1');
    }
});

test('resolve requirement_node_tasks with a controlled node deep link', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_node_tasks',
        params: {
            requirement_id: 'REQ-A',
            node_code: 'P3',
            prompt_create_for_current_user: '1',
            show_all_tasks: '1',
        },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(
            r.path,
            '/project-space/requirements-v2?requirementId=REQ-A&agentNodeCode=P3&agentPromptCreate=1&agentShowAllTasks=1',
        );
    }
});

test('resolve requirement_node_tasks with a fallback node', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_node_tasks',
        params: {
            requirement_id: 'REQ-A',
            node_code: 'V1',
            fallback_node_code: 'P3',
        },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(
            r.path,
            '/project-space/requirements-v2?requirementId=REQ-A&agentNodeCode=V1&agentFallbackNodeCode=P3',
        );
    }
});

test('resolve requirement_detail_tab with a controlled tab', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_detail_tab',
        params: { requirement_id: 'REQ-A', tab: 'bugs' },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(
            r.path,
            '/project-space/requirements-v2?requirementId=REQ-A&agentTab=bugs',
        );
    }
});

test('rejects an unsupported requirement detail tab', () => {
    const r = resolveAgentRoute({
        routeKey: 'requirement_detail_tab',
        params: { requirement_id: 'REQ-A', tab: 'admin' },
    });
    assert.equal(r.ok, false);
    if (!r.ok) assert.equal(r.reason, 'invalid');
});

test('resolve project_detail', () => {
    const r = resolveAgentRoute({
        routeKey: 'project_detail',
        target: { type: 'project', id: 'PROJ-1' },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(r.path, '/project-space/projects/PROJ-1');
    }
});

test('resolve bug_detail', () => {
    const r = resolveAgentRoute({
        routeKey: 'bug_detail',
        target: { type: 'bug', id: 'BUG-ID-1', title: '支付失败' },
    });
    assert.equal(r.ok, true);
    if (r.ok) {
        assert.equal(r.path, '/project-space/bugs/BUG-ID-1');
    }
});

test('resolve workbench', () => {
    const r = resolveAgentRoute({ routeKey: 'workbench' });
    assert.equal(r.ok, true);
    if (r.ok) assert.equal(r.path, '/');
});

test('unsupported route_key', () => {
    const r = resolveAgentRoute({ routeKey: 'secret_admin' });
    assert.equal(r.ok, false);
    if (!r.ok) assert.equal(r.reason, 'unsupported_route');
});

test('missing requirement id', () => {
    const r = resolveAgentRoute({ routeKey: 'requirement_detail' });
    assert.equal(r.ok, false);
    if (!r.ok) assert.equal(r.reason, 'missing_id');
});

test('formatBoundContextLabel hides internal context ids', () => {
    assert.equal(
        formatBoundContextLabel({
            pageType: 'requirement_detail',
            pageContextId: 'REQ-A',
            entityTitle: '支付',
        }),
        '需求 · 支付',
    );
    assert.equal(
        formatBoundContextLabel({
            pageType: 'project_detail',
            pageContextId: 'PROJ-1',
        }),
        '项目详情',
    );
    assert.equal(
        formatBoundContextLabel({ pageType: 'workbench', pageContextId: 'global' }),
        '工作台',
    );
});

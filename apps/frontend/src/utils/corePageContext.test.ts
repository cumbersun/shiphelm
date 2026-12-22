import assert from 'node:assert/strict';
import test from 'node:test';
import { listRead } from '../views/codrive-agent/context/pageRead';
import { buildContextEnvelope } from './pageContext';

const inputs = [
    ['/board/req/work-items/wi', '', 'requirement', 'req', 'wi'],
    ['/project-space/requirements/req/work-items/wi', '', 'requirement', 'req', 'wi'],
    ['/project-space/requirements/req/REQ-1', '', 'requirement', 'req'],
    ['/project-space/bugs/bug/detail', '', 'bug', 'bug'],
    ['/project-space/projects/project', '?requirementId=req', 'requirement', 'req'],
    ['/', '?bug=bug', 'bug', 'bug'],
    ['/project-space/requirements-v2', '?requirementId=req&bugId=bug', 'bug', 'bug'],
    ['/project-space/tasks', '?independentTask=mis', 'mission', 'mis'],
    ['/project-space/feedbacks', '?feedbackId=fb', 'feedback', 'fb'],
    ['/test-cases/sets/set', '', 'case_set', 'set'],
    ['/project-space/view-management/view', '?independentTask=mis', 'mission', 'mis'],
];
for (const [pathname, search, type, id, workItemId] of inputs) {
    test(pathname + search, () => {
        const result = buildContextEnvelope({ pathname, search, spaceId: 'space' });
        assert.equal(result.entity?.type, type);
        assert.equal(result.entity.id, id);
        assert.equal(result.entity.workItemId, workItemId);
        assert.equal(result.space?.id, 'space');
    });
}
test('long titles preserve scope and typed keys within 2048 bytes', () => {
    const result = buildContextEnvelope({ pathname: '/board/r', spaceId: 'space', entitySummary: { title: '验'.repeat(2000) } });
    assert.ok(Buffer.byteLength(JSON.stringify(result)) <= 2048);
    assert.equal(result.space?.id, 'space');
    assert.equal(result.entity?.id, 'r');
});

test('active view interprets a legacy preview id using the view entity', () => {
    for (const [viewEntity, type] of [['tasks', 'mission'], ['projects', 'project'], ['bugs', 'bug'], ['requirements', 'requirement']] as const) {
        const result = buildContextEnvelope({ pathname: '/project-space/view-management/v', search: '?previewId=x&spaceId=a', snapshot: { viewEntity } });
        assert.equal(result.entity?.type, type);
        assert.equal(result.entity?.id, 'x');
        assert.equal(result.viewId, 'v');
    }
});
test('scoped list filter does not act as a project drawer; detaching drops filters and view', () => {
    const input = { pathname: '/project-space/requirements-v2', search: '?spaceId=a&projectId=p&viewId=v', snapshot: { filters: { keyword: '回归' } } };
    const list = buildContextEnvelope(input);
    assert.equal(list.entity, undefined);
    assert.deepEqual(list.filters, input.snapshot.filters);
    const detached = buildContextEnvelope({ ...input, detached: true });
    assert.equal(detached.space?.id, 'a');
    assert.equal(detached.viewId, undefined);
    assert.equal(detached.filters, undefined);
    assert.equal(detached.entity, undefined);
    assert.equal(detached.defaultRead, undefined);
    assert.deepEqual(detached.page, { route: '', title: '' });
    assert.match(detached.referenceUsage ?? '', /已解除页面关联/);
});


test('work item deep link uses the same section as a drawer and waits for the verified object', () => {
    const pathname = '/board/r/work-items/w';
    const pending = buildContextEnvelope({ pathname, snapshot: { workItem: null } });
    assert.equal(pending.entity?.section, 'work_item');
    assert.equal(pending.entity?.sectionRef, 'w');
    assert.ok(pending.defaultRead && 'unavailable' in pending.defaultRead);
    const loaded = buildContextEnvelope({ pathname, snapshot: { workItem: { id: 'w', requirementId: 'r', title: '开发验证' } } });
    assert.equal(loaded.entity?.workItemTitle, '开发验证');
    assert.deepEqual(loaded.defaultRead, { tool: 'codrive.work_item.get', args: { work_item: 'w' } });
});

test('requirement toolbar keyword preserves number and title search', () => {
    assert.deepEqual(listRead('requirements', { keyword: 'REQ-1744' }, 'space'), {
        tool: 'codrive.requirement.list', args: { space_id: 'space', keyword: 'REQ-1744' },
    });
});

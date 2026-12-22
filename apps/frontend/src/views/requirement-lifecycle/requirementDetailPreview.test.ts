import assert from 'node:assert/strict';
import test from 'node:test';
import {
    ACCEPTANCE_DOCUMENT_VIEW_PARAM,
    BUG_ID_QUERY_PARAM,
    REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH,
    REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH,
    REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT,
    REQUIREMENT_ID_QUERY_PARAM,
    REQUIREMENT_PREVIEW_ID_PARAM,
    REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM,
    attachRequirementReturnTo,
    buildRequirementDetailFullPagePath,
    buildRequirementWorkItemExecutionPath,
    mergeRequirementDrawerShareSearchParams,
    readOpenedBugId,
    readOpenedProjectId,
    readOpenedRequirementId,
    readRequirementExecutionWorkItemId,
    readRequirementDrawerShareParams,
    resolveCanonicalRequirementSpaceId,
    safeRequirementReturnPath,
    shouldOpenRequirementDetailDrawer,
} from './requirementDetailPreview';

test('nested requirement preview does not inherit the host task', () => {
    const params = new URLSearchParams('requirementId=current&workItemId=current-task');
    assert.equal(readRequirementExecutionWorkItemId(params, 'history'), '');
    assert.equal(readRequirementExecutionWorkItemId(params, 'current'), 'current-task');
    assert.equal(readRequirementExecutionWorkItemId(new URLSearchParams('previewRequirementId=current&workItemId=current-task'), 'current'), 'current-task');
});

test('uses 65% drawer width with 960px minimum', () => {
    assert.equal(REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, 960);
    assert.equal(
        REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH,
        'max(960px, min(max(960px, 65vw), calc(100vw - 48px)))',
    );
});

test('opens drawer at or above 1160px viewport', () => {
    assert.equal(shouldOpenRequirementDetailDrawer(1160), true);
    assert.equal(shouldOpenRequirementDetailDrawer(1400), true);
    assert.equal(shouldOpenRequirementDetailDrawer(1159), false);
    assert.equal(shouldOpenRequirementDetailDrawer(800), false);
});

test('builds full-page requirement detail path', () => {
    assert.equal(
        buildRequirementDetailFullPagePath('req-1', { searchParams: { spaceId: 'space-1' } }),
        '/project-space/requirements/req-1?spaceId=space-1',
    );
    assert.equal(
        buildRequirementDetailFullPagePath('req-2'),
        '/project-space/requirements/req-2',
    );
});

test('fullscreen breakpoint constant is 1160', () => {
    assert.equal(REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT, 1160);
});

test('builds fullscreen work-item execution path', () => {
    assert.equal(
        buildRequirementWorkItemExecutionPath('req-1', 'wi-1', { searchParams: { spaceId: 'space-1' } }),
        '/project-space/requirements/req-1/work-items/wi-1?spaceId=space-1',
    );
    assert.equal(
        buildRequirementWorkItemExecutionPath('req-1', 'wi-1', { routeBase: 'board' }),
        '/board/req-1/work-items/wi-1',
    );
});

test('document entry carries an explicit view mode while task entry does not', () => {
    const taskPath = buildRequirementWorkItemExecutionPath('req-1', 'wi-1');
    const documentPath = buildRequirementWorkItemExecutionPath('req-1', 'wi-1', {
        searchParams: { [ACCEPTANCE_DOCUMENT_VIEW_PARAM]: '1' },
    });
    assert.equal(new URL(taskPath, 'http://localhost').searchParams.has(ACCEPTANCE_DOCUMENT_VIEW_PARAM), false);
    assert.equal(new URL(documentPath, 'http://localhost').searchParams.get(ACCEPTANCE_DOCUMENT_VIEW_PARAM), '1');
});

test('reads opened requirement and bug ids from standard query names first', () => {
    const params = new URLSearchParams(
        `spaceId=space-1&${REQUIREMENT_ID_QUERY_PARAM}=req-1&${BUG_ID_QUERY_PARAM}=bug-1`,
    );
    assert.equal(readOpenedRequirementId(params), 'req-1');
    assert.equal(readOpenedBugId(params), 'bug-1');

    const legacy = new URLSearchParams('previewId=req-legacy&previewBugId=bug-legacy');
    assert.equal(readOpenedRequirementId(legacy), 'req-legacy');
    assert.equal(readOpenedBugId(legacy), 'bug-legacy');

    const project = new URLSearchParams('previewProjectId=proj-old');
    assert.equal(readOpenedProjectId(project), 'proj-old');
    assert.equal(readOpenedProjectId(new URLSearchParams('projectId=proj-1')), 'proj-1');
});

test('merges and reads drawer share search params', () => {
    const merged = mergeRequirementDrawerShareSearchParams(
        new URLSearchParams('spaceId=space-1'),
        { previewRequirementId: 'req-1', workItemId: 'wi-1' },
    );
    assert.equal(merged.get('spaceId'), 'space-1');
    assert.equal(merged.get(REQUIREMENT_ID_QUERY_PARAM), 'req-1');
    assert.equal(merged.get(REQUIREMENT_PREVIEW_ID_PARAM), null);
    assert.equal(merged.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM), 'wi-1');

    const fromAlias = readRequirementDrawerShareParams(
        new URLSearchParams('spaceId=space-1&previewRequirementId=req-old'),
    );
    assert.deepEqual(fromAlias, { previewRequirementId: 'req-old', workItemId: null });

    const withLegacy = mergeRequirementDrawerShareSearchParams(
        new URLSearchParams('spaceId=space-1&previewRequirementId=req-old&bugId=bug-1'),
        { previewRequirementId: 'req-1', workItemId: null },
    );
    assert.equal(withLegacy.get(REQUIREMENT_ID_QUERY_PARAM), 'req-1');
    assert.equal(withLegacy.get(REQUIREMENT_PREVIEW_ID_PARAM), null);
    assert.equal(withLegacy.get(BUG_ID_QUERY_PARAM), null);

    const cleared = mergeRequirementDrawerShareSearchParams(merged, {
        previewRequirementId: null,
        workItemId: null,
    });
    assert.equal(cleared.get(REQUIREMENT_ID_QUERY_PARAM), null);
    assert.equal(cleared.get(REQUIREMENT_PREVIEW_ID_PARAM), null);
    assert.equal(cleared.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM), null);
    assert.equal(cleared.get('spaceId'), 'space-1');
});

test('safeRequirementReturnPath only allows internal relative paths', () => {
    assert.equal(safeRequirementReturnPath('/project-space/requirements?spaceId=s1'), '/project-space/requirements?spaceId=s1');
    assert.equal(safeRequirementReturnPath('/resource-calendar/42'), '/resource-calendar/42');
    assert.equal(safeRequirementReturnPath('https://evil.example/x'), '');
    assert.equal(safeRequirementReturnPath('//host/x'), '');
    assert.equal(safeRequirementReturnPath(''), '');
    assert.equal(safeRequirementReturnPath(null), '');
});

test('attachRequirementReturnTo adds encoded source path as a single returnTo param', () => {
    const attached = attachRequirementReturnTo(
        '/project-space/requirements/req-1?spaceId=space-1',
        '/project-space/view-management/v-1?tab=active&page=2',
    );
    const [base, query] = attached.split('?');
    assert.equal(base, '/project-space/requirements/req-1');
    const params = new URLSearchParams(query);
    assert.equal(params.get('spaceId'), 'space-1');
    assert.equal(
        params.get('returnTo'),
        '/project-space/view-management/v-1?tab=active&page=2',
    );
});

test('attachRequirementReturnTo never points back at a requirement detail route', () => {
    assert.doesNotMatch(
        attachRequirementReturnTo('/project-space/requirements/req-1', '/project-space/requirements/req-1'),
        /returnTo=/,
    );
    assert.doesNotMatch(
        attachRequirementReturnTo('/project-space/requirements/req-1', '/project-space/requirements/other/extra'),
        /returnTo=/,
    );
    assert.doesNotMatch(
        attachRequirementReturnTo('/project-space/requirements/req-1', '/board/req-1'),
        /returnTo=/,
    );
});

test('resolveCanonicalRequirementSpaceId 自愈规则', () => {
    const allowed = new Set(['space-a', 'space-b']);
    // URL 缺 spaceId → 自愈为需求所属空间
    assert.equal(resolveCanonicalRequirementSpaceId('space-a', null, allowed), 'space-a');
    assert.equal(resolveCanonicalRequirementSpaceId('space-a', '  ', allowed), 'space-a');
    // 已一致 → 不改写
    assert.equal(resolveCanonicalRequirementSpaceId('space-a', 'space-a', allowed), null);
    // 冲突但需求所属空间用户可见 → 纠正
    assert.equal(resolveCanonicalRequirementSpaceId('space-b', 'space-a', allowed), 'space-b');
    // 冲突且需求所属空间不在可见列表 → 不改写（避免与布局层死循环）
    assert.equal(resolveCanonicalRequirementSpaceId('space-x', 'space-a', allowed), null);
    // 需求自身无空间信息 → 不动
    assert.equal(resolveCanonicalRequirementSpaceId(undefined, 'space-a', allowed), null);
    assert.equal(resolveCanonicalRequirementSpaceId('', null, allowed), null);
});


test('task navigation clears only the old conversation selection', () => {
    const current = new URLSearchParams('requirementId=req-1&workItemId=wi-1&execution_conversation=c-1&task_tab=execution&spaceId=s-1&viewId=v-1');
    for (const next of [
        { previewRequirementId: 'req-1', workItemId: 'wi-2' },
        { previewRequirementId: 'req-2', workItemId: 'wi-2' },
        { previewRequirementId: 'req-1', workItemId: null },
    ]) {
        const result = mergeRequirementDrawerShareSearchParams(current, next);
        assert.equal(result.has('execution_conversation'), false);
        assert.equal(result.get('task_tab'), 'execution');
        assert.equal(result.get('spaceId'), 's-1');
        assert.equal(result.get('viewId'), 'v-1');
    }
    assert.equal(current.get('execution_conversation'), 'c-1');
});

test('same task navigation preserves the selected conversation and deep link', () => {
    const current = new URLSearchParams('requirementId=req-1&workItemId=wi-1&execution_conversation=c-1');
    const result = mergeRequirementDrawerShareSearchParams(current, { previewRequirementId: 'req-1', workItemId: 'wi-1' });
    assert.equal(result.get('execution_conversation'), 'c-1');
});

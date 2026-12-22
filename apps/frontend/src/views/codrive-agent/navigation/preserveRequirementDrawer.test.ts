import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveRequirementNavigationTarget } from './preserveRequirementDrawer.ts';

const FULL = '/project-space/requirements/REQ-NEW';

test('抽屉开着：同 pathname 换参，保留其余参数（半屏形态不变）', () => {
    const out = resolveRequirementNavigationTarget(FULL, {
        pathname: '/project-space/requirements',
        search: '?spaceId=space_001&previewRequirementId=REQ-OLD',
    });
    const url = new URL(out, 'https://x');
    assert.equal(url.pathname, '/project-space/requirements');
    assert.equal(url.searchParams.get('previewRequirementId'), 'REQ-NEW');
    assert.equal(url.searchParams.get('spaceId'), 'space_001');
});

test('抽屉没开：原样返回全屏路径（master 版列表页永远走这条）', () => {
    assert.equal(
        resolveRequirementNavigationTarget(FULL, {
            pathname: '/project-space/requirements',
            search: '?spaceId=space_001',
        }),
        FULL,
    );
});

test('参数存在但为空串：视为没开抽屉', () => {
    assert.equal(
        resolveRequirementNavigationTarget(FULL, {
            pathname: '/project-space/requirements',
            search: '?previewRequirementId=',
        }),
        FULL,
    );
});

test('工作台等其他抽屉宿主页同样生效（认参数不认 pathname）', () => {
    const out = resolveRequirementNavigationTarget(FULL, {
        pathname: '/dashboard',
        search: '?previewRequirementId=REQ-OLD',
    });
    assert.equal(out, '/dashboard?previewRequirementId=REQ-NEW');
});

test('带 query 的详情路径（agentTab 等）不改写', () => {
    const tabPath = '/project-space/requirements/REQ-NEW?agentTab=tasks';
    assert.equal(
        resolveRequirementNavigationTarget(tabPath, {
            pathname: '/project-space/requirements',
            search: '?previewRequirementId=REQ-OLD',
        }),
        tabPath,
    );
});

test('非需求详情路径（Bug 等）不改写', () => {
    const bugPath = '/project-space/bugs/BUG-1';
    assert.equal(
        resolveRequirementNavigationTarget(bugPath, {
            pathname: '/project-space/requirements',
            search: '?previewRequirementId=REQ-OLD',
        }),
        bugPath,
    );
});

test('已编码的 id 解码后再写入，不产生双重编码', () => {
    const out = resolveRequirementNavigationTarget('/project-space/requirements/a%20b', {
        pathname: '/project-space/requirements',
        search: '?previewRequirementId=REQ-OLD',
    });
    assert.equal(new URL(out, 'https://x').searchParams.get('previewRequirementId'), 'a b');
});

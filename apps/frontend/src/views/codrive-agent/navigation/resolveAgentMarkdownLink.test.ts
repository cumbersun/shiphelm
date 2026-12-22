import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isAgentMarkdownExternalHref,
    resolveAgentMarkdownInternalHref,
} from './resolveAgentMarkdownLink';

test('accepts controlled Agent markdown routes', () => {
    assert.equal(resolveAgentMarkdownInternalHref('/'), '/');
    assert.equal(resolveAgentMarkdownInternalHref('/skills'), '/skills');
    assert.equal(
        resolveAgentMarkdownInternalHref(
            '/project-space/requirements?status=pending#list',
        ),
        '/project-space/requirements?status=pending#list',
    );
    // T119：旧式需求详情路径统一改写为 requirements-v2 抽屉路由（原 query 保留）。
    assert.equal(
        resolveAgentMarkdownInternalHref(
            '/project-space/requirements/REQ-1?agentNodeCode=P3',
        ),
        '/project-space/requirements-v2?agentNodeCode=P3&requirementId=REQ-1',
    );
    assert.equal(
        resolveAgentMarkdownInternalHref(
            '/project-space/requirements/9a8bf226-fc7d-4787-9624-dcba7407916f?spaceId=746268e4-4960-4d6e-aabb-e25278cfae8a',
        ),
        '/project-space/requirements-v2?spaceId=746268e4-4960-4d6e-aabb-e25278cfae8a&requirementId=9a8bf226-fc7d-4787-9624-dcba7407916f',
    );
    assert.equal(
        resolveAgentMarkdownInternalHref(
            '/project-space/requirements-v2?spaceId=SPACE-1&requirementId=REQ-1',
        ),
        '/project-space/requirements-v2?spaceId=SPACE-1&requirementId=REQ-1',
    );
    assert.equal(
        resolveAgentMarkdownInternalHref('/project-space/projects/PROJ-1'),
        '/project-space/projects/PROJ-1',
    );
    assert.equal(
        resolveAgentMarkdownInternalHref('/project-space/bugs/BUG-1'),
        '/project-space/bugs/BUG-1',
    );
});

test('rejects external, protocol-relative, and unlisted internal routes', () => {
    for (const href of [
        'https://example.com',
        '//example.com/project-space/requirements',
        '/\\example.com',
        '/admin',
        '/project-space/skills',
        'javascript:alert(1)',
        undefined,
    ]) {
        assert.equal(resolveAgentMarkdownInternalHref(href), null, String(href));
    }
});

test('recognizes only supported external link protocols', () => {
    assert.equal(isAgentMarkdownExternalHref('https://example.com'), true);
    assert.equal(isAgentMarkdownExternalHref('http://example.com'), true);
    assert.equal(isAgentMarkdownExternalHref('mailto:user@example.com'), true);
    assert.equal(isAgentMarkdownExternalHref('tel:10086'), true);
    assert.equal(isAgentMarkdownExternalHref('javascript:alert(1)'), false);
    assert.equal(isAgentMarkdownExternalHref('/project-space/requirements'), false);
});

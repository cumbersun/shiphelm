/**
 * @file src/api/projectContract.test.ts
 * @module api
 * @description 项目详情改版前端接口字段与项目标签路由的源码契约测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const requirementApiSource = readFileSync(new URL('./requirementApi.ts', import.meta.url), 'utf8');
const tagApiSource = readFileSync(new URL('./tagApi.ts', import.meta.url), 'utf8');

test('project contracts expose the project-refactor fields and filters', () => {
    for (const field of [
        'healthStatus',
        'projectLevel',
        'progressDescription',
        'relatedProjectIds',
        'relatedProjects',
        'requirementCount',
        'tags',
    ]) {
        assert.match(requirementApiSource, new RegExp(field));
    }
});

test('tag API supports project tag replacement on the project endpoint', () => {
    assert.match(tagApiSource, /WorkItemTagEntity = 'requirement' \| 'bug' \| 'project'/);
    assert.match(tagApiSource, /\/api\/projects\/\$\{encodeURIComponent\(id\)\}\/tags/);
});

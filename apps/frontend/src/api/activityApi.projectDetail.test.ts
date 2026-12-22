/**
 * @file src/api/activityApi.projectDetail.test.ts
 * @module api
 * @description 项目进展 Activity 写入后仅合并项目详情 healthStatus。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./activityApi.ts', import.meta.url), 'utf8');

test('patches only project detail healthStatus after publishing project progress', () => {
    assert.match(source, /patchProjectDetailHealthStatus/);
    assert.match(source, /\{ \.\.\.current, healthStatus: normalized \}/);
    assert.match(
        source,
        /useCreateActivityTopicMutation[\s\S]*?patchProjectDetailHealthStatus\(queryClient, input\.objectId, input\.riskType\)/,
    );
    assert.doesNotMatch(
        source,
        /useCreateActivityTopicMutation[\s\S]*?invalidateQueries\(\{ queryKey: \['project-detail'/,
    );
});

test('patches only project detail healthStatus after editing project progress health', () => {
    assert.match(
        source,
        /useUpdateActivityTopicMutation[\s\S]*?patchProjectDetailHealthStatus\(queryClient, input\.objectId, input\.riskType\)/,
    );
});

test('refreshes healthStatus only after deleting project topics', () => {
    assert.match(source, /refreshProjectDetailHealthStatusOnly/);
    assert.match(source, /\{ \.\.\.current, healthStatus: fresh\.healthStatus \}/);
    assert.match(
        source,
        /useDeleteActivityTopicMutation[\s\S]*?refreshProjectDetailHealthStatusOnly\(queryClient, input\.objectId\)/,
    );
});

/**
 * @file src/views/project-space/project-manage/detail/tabs/projectActivityModel.test.ts
 * @module project-space/project-manage/detail
 * @description 项目普通动态与项目进展到 Activity 请求的映射测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildProjectActivityCreateInput,
    getProjectActivityComposerValue,
    PROJECT_PROGRESS_TEMPLATE,
} from './projectActivityModel.ts';

const payload = {
    content: '本周完成联调',
    contentFormat: 'markdown' as const,
    mentionedUserIds: ['u1'],
    attachments: [],
};

test('posts a regular project activity as a comment payload', () => {
    assert.deepEqual(buildProjectActivityCreateInput('comment', 'p1', payload), {
        objectType: 'project',
        objectId: 'p1',
        ...payload,
    });
});

test('posts project progress as an independently typed topic with its health status', () => {
    const progressPayload = { ...payload, riskType: 'normal' };
    assert.deepEqual(buildProjectActivityCreateInput('progress', 'p1', progressPayload), {
        objectType: 'project',
        objectId: 'p1',
        ...progressPayload,
        title: '项目进展',
        subType: 'progress',
        riskType: 'normal',
    });
    assert.match(PROJECT_PROGRESS_TEMPLATE, /核心进度：[\s\S]*当前风险：[\s\S]*需要升级协调的事项：/);
    assert.equal(PROJECT_PROGRESS_TEMPLATE, '核心进度：  \n当前风险：  \n需要升级协调的事项：');
});

test('prefills only project progress mode', () => {
    assert.equal(getProjectActivityComposerValue('comment'), undefined);
    assert.equal(getProjectActivityComposerValue('progress'), PROJECT_PROGRESS_TEMPLATE);
});

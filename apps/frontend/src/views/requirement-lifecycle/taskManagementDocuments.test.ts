import assert from 'node:assert/strict';
import test from 'node:test';
import type { CardDetailAssignee, WorkItem } from '@/types/requirementWorkflow';
import {
    buildWorkItemFinalDocumentEntries,
    filterWorkItemDocumentEntriesByCardKeys,
    getWorkItemArtifactPreviewResolveOptions,
    resolveWorkItemArtifactDisplayTime,
    resolveWorkItemArtifactId,
    resolveWorkItemArtifactName,
    resolveWorkItemArtifactProducerAvatar,
    resolveWorkItemArtifactProducerName,
    resolveWorkItemArtifacts,
    workItemBelongsToCardKeys,
    canCurrentUserDeleteWorkItemArtifact,
    resolveWorkItemArtifactDeleteTarget,
} from './taskManagementDocuments.ts';

test('uses final artifacts for task generated documents', () => {
    const artifacts = resolveWorkItemArtifacts({
        artifacts: [{ id: 'draft-1', title: '草稿' }],
        finalArtifacts: [{ id: 'final-1', title: '最终稿' }],
    });

    assert.deepEqual(artifacts, [{ id: 'final-1', title: '最终稿' }]);
});

test('falls back to legacy artifacts when final artifacts are empty', () => {
    const artifacts = resolveWorkItemArtifacts({
        artifacts: [{ id: 'artifact-1', title: '旧字段文档' }],
        finalArtifacts: [],
    });

    assert.deepEqual(artifacts, [{ id: 'artifact-1', title: '旧字段文档' }]);
});

test('resolves preview artifact id from final artifact id', () => {
    assert.equal(resolveWorkItemArtifactId({ id: 'final-artifact-1' }), 'final-artifact-1');
    assert.equal(resolveWorkItemArtifactId({ artifactId: 'artifact-1', id: 'row-1' }), 'artifact-1');
    assert.equal(resolveWorkItemArtifactId({ documentId: 'doc-1', id: 'doc-1' }), '');
});

test('resolves task document display name', () => {
    assert.equal(resolveWorkItemArtifactName({ title: '需求文档' }), '需求文档');
    assert.equal(resolveWorkItemArtifactName({ fileName: 'requirement.md' }), 'requirement.md');
    assert.equal(resolveWorkItemArtifactName({}), '未命名文档');
});

test('forces task generated document preview to refresh remote content', () => {
    assert.deepEqual(getWorkItemArtifactPreviewResolveOptions(), {
        forceRefresh: true,
        preferRemoteContent: true,
    });
});

test('builds final document entries from work items and filters by card keys', () => {
    const items = [
        {
            id: 'wi-1',
            requirementId: 'req-1',
            requirementNodeId: 'node-a',
            nodeCode: 'node-a',
            nodeTitle: '需求文档生成',
            workItemType: 'requirement',
            title: '任务 A',
            assigneeName: 'Alice',
            status: 'completed',
            finalArtifacts: [{ id: 'final-1', title: '需求文档.md' }],
            artifacts: [{ id: 'draft-1', title: '草稿.md' }],
        },
        {
            id: 'wi-2',
            requirementId: 'req-1',
            requirementNodeId: 'node-b',
            nodeCode: 'node-b',
            nodeTitle: 'UI 设计',
            workItemType: 'requirement',
            title: '任务 B',
            assigneeName: 'Bob',
            status: 'in_progress',
            finalArtifacts: [{ id: 'final-2', title: '设计稿.html' }],
        },
    ] as WorkItem[];

    const entries = buildWorkItemFinalDocumentEntries(items);
    assert.equal(entries.length, 2);
    assert.deepEqual(
        filterWorkItemDocumentEntriesByCardKeys(entries, ['node-a']).map((entry) => entry.artifact.title),
        ['需求文档.md'],
    );
});

test('resolves artifact producer name with work item fallback', () => {
    const workItem = { assigneeName: 'Alice', assigneeUserKey: 'alice' } as WorkItem;
    assert.equal(
        resolveWorkItemArtifactProducerName({ producer: { id: 'u1', userKey: 'bob', username: 'Bob' } as CardDetailAssignee }, workItem),
        'Bob',
    );
    assert.equal(resolveWorkItemArtifactProducerName({}, workItem), 'Alice');
    assert.equal(resolveWorkItemArtifactProducerName({}), '');
});

test('formats artifact display time with seconds', () => {
    assert.equal(
        resolveWorkItemArtifactDisplayTime({ updatedAt: '2026-07-04T12:12:12.000Z' }),
        '07-04 20:12:12',
    );
    assert.equal(
        resolveWorkItemArtifactDisplayTime({ createdAt: '2026-07-04T04:12:12.000Z' }),
        '07-04 12:12:12',
    );
});

test('resolves artifact producer avatar with work item fallback', () => {
    const workItem = { assigneeAvatarUrl: 'https://example.com/alice.png' } as WorkItem;
    assert.equal(
        resolveWorkItemArtifactProducerAvatar({ producer: { id: 'u1', userKey: 'bob', username: 'Bob', avatarUrl: 'https://example.com/bob.png' } as CardDetailAssignee }, workItem),
        'https://example.com/bob.png',
    );
    assert.equal(resolveWorkItemArtifactProducerAvatar({}, workItem), 'https://example.com/alice.png');
    assert.equal(resolveWorkItemArtifactProducerAvatar({}), '');
});

test('falls back to work item time when artifact has no timestamp', () => {
    const workItem = {
        completedAt: '2026-07-04T04:12:12.000Z',
        updatedAt: '2026-07-03T04:12:12.000Z',
    } as WorkItem;
    assert.equal(resolveWorkItemArtifactDisplayTime({}, workItem), '07-04 12:12:12');
});

test('matches work items against multiple card keys', () => {
    const item = {
        id: 'wi-1',
        requirementId: 'req-1',
        requirementNodeId: 'node-internal',
        nodeCode: 'node-a',
        nodeTitle: '需求文档生成',
        workItemType: 'requirement',
        title: '任务 A',
        assigneeName: 'Alice',
        status: 'completed',
    } as WorkItem;

    assert.equal(workItemBelongsToCardKeys(item, ['node-a']), true);
    assert.equal(workItemBelongsToCardKeys(item, ['node-internal']), true);
    assert.equal(workItemBelongsToCardKeys(item, ['node-b']), false);
});

test('resolves delete target ids for artifact and document entries', () => {
    assert.deepEqual(
        resolveWorkItemArtifactDeleteTarget({ artifactId: 'artifact-1', id: 'row-1' }),
        { artifactId: 'artifact-1' },
    );
    assert.deepEqual(
        resolveWorkItemArtifactDeleteTarget({ documentId: 'doc-1', id: 'doc-1' }),
        { documentId: 'doc-1' },
    );
    assert.deepEqual(
        resolveWorkItemArtifactDeleteTarget({ id: 'artifact-from-final-summary' }),
        { artifactId: 'artifact-from-final-summary' },
    );
    assert.deepEqual(
        resolveWorkItemArtifactDeleteTarget({
            id: 'final-1',
            title: '需求文档.md',
        }),
        { artifactId: 'final-1' },
    );
});

test('allows deleting own documents and lets super admin delete any document', () => {
    const workItem = {
        assigneeUserId: 'user-a',
        assigneeUserKey: 'alice',
    } as WorkItem;
    const ownArtifact = {
        artifactId: 'artifact-1',
        producer: { id: 'user-a', userKey: 'alice', username: 'Alice' } as CardDetailAssignee,
    };
    const otherArtifact = {
        artifactId: 'artifact-2',
        producer: { id: 'user-b', userKey: 'bob', username: 'Bob' } as CardDetailAssignee,
    };
    const currentUser = { userId: 'user-a', user_key: 'alice', username: 'Alice' };

    assert.equal(canCurrentUserDeleteWorkItemArtifact(ownArtifact, workItem, currentUser, false), true);
    assert.equal(canCurrentUserDeleteWorkItemArtifact(otherArtifact, workItem, currentUser, false), false);
    assert.equal(canCurrentUserDeleteWorkItemArtifact(otherArtifact, workItem, currentUser, true), true);
});

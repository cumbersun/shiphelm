import { describe, expect, it } from 'vitest';
import type { ActivityTimelineItem } from '@/api/activityApi';
import { resolveActivityRelationTarget } from './activityRelationLink';

function itemWith(overrides: Partial<ActivityTimelineItem> = {}): ActivityTimelineItem {
    return {
        id: 'evt-1',
        objectType: 'bug',
        objectId: 'bug-1',
        itemType: 'system_event',
        occurredAt: 0,
        createdAt: 0,
        ...overrides,
    } as ActivityTimelineItem;
}

describe('resolveActivityRelationTarget', () => {
    it('uses each feedback value target and encodes Bug detail URLs', () => {
        const item = itemWith({ objectType: 'feedback', objectId: 'feedback-1' });
        expect(resolveActivityRelationTarget(item, { type: 'relation', display: 'BUG-1', relationTarget: { objectType: 'bug', objectId: 'bug/1?x', spaceId: 'space 1' } })?.href)
            .toBe('/project-space/bugs/bug%2F1%3Fx?spaceId=space+1');
        expect(resolveActivityRelationTarget(item, { type: 'relation', display: 'REQ-1', relationTarget: { objectType: 'requirement', objectId: 'req-1', spaceId: 'space-1' } })?.href)
            .toBe('/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-1');
    });

    it('does not reconstruct feedback links from raw IDs or stale event targets', () => {
        const item = itemWith({ objectType: 'feedback', detailTarget: { targetType: 'relation', objectType: 'requirement', objectId: 'req-1', spaceId: 'space-1' } });
        for (const display of ['Bug（已删除或不可访问）', 'REQ-1 历史名称']) {
            expect(resolveActivityRelationTarget(item, { type: 'relation', raw: 'req-1', display })).toBeNull();
        }
        expect(resolveActivityRelationTarget(item)).toBeNull();
    });

    it('resolves a requirement relation to a requirements-v2 deep link', () => {
        const item = itemWith({
            detailTarget: { targetType: 'relation', objectType: 'requirement', objectId: 'req-1', spaceId: 'space-1' },
        });
        const target = resolveActivityRelationTarget(item);
        expect(target).not.toBeNull();
        expect(target?.href).toBe('/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-1');
    });

    it('resolves a task relation using the event object as the owning requirement', () => {
        const item = itemWith({
            objectType: 'requirement',
            objectId: 'req-9',
            detailTarget: { targetType: 'relation', objectType: 'task', objectId: 'wi-1', spaceId: 'space-2' },
        });
        const target = resolveActivityRelationTarget(item);
        expect(target?.href).toBe('/project-space/requirements-v2?spaceId=space-2&previewRequirementId=req-9&workItemId=wi-1');
    });

    it('reads detailTarget nested inside detail', () => {
        const item = itemWith({
            detail: {
                detailTarget: { targetType: 'relation', objectType: 'requirement', objectId: 'req-2', spaceId: 'space-3' },
            },
        });
        const target = resolveActivityRelationTarget(item);
        expect(target?.href).toBe('/project-space/requirements-v2?spaceId=space-3&previewRequirementId=req-2');
    });

    it('returns null for non-relation targets', () => {
        expect(resolveActivityRelationTarget(itemWith({ detailTarget: { targetType: 'field', fieldKey: 'status' } }))).toBeNull();
        expect(resolveActivityRelationTarget(itemWith({}))).toBeNull();
    });

    it('encodes independent Mission navigation using its own space', () => {
        const target = resolveActivityRelationTarget(itemWith({detail: {detailTarget: {targetType: 'relation', objectType: 'mission', objectId: 'review&id', spaceId: 'review space', missionNo: 'MIS-0123'}}}));
        expect(target?.href).toBe('/project-space/tasks?spaceId=review+space&independentTask=review%26id');
        expect(target?.missionNo).toBe('MIS-0123');
    });

    it('keeps deleted snapshots non-navigable and tolerates missing space', () => {
        const target = resolveActivityRelationTarget(itemWith({
            objectType: 'requirement',
            detailTarget: { targetType: 'relation', objectType: 'task', objectId: 'wi-1', objectName: '历史任务', deleted: true },
        }));
        expect(target?.deleted).toBe(true);
        expect(target?.href).toBeUndefined();
        expect(target?.objectName).toBe('历史任务');
    });
});

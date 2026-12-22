import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { workItemPatchAffectsWorkbenchProjection } from './workItemProjectionModel';

const workItemsApiSource = readFileSync(new URL('./workItemsApi.ts', import.meta.url), 'utf8');

test('workbench projections refresh for fields rendered by workbench cards', () => {
    assert.equal(workItemPatchAffectsWorkbenchProjection({ status: 'in_progress' }), true);
    assert.equal(workItemPatchAffectsWorkbenchProjection({ assignee_user_id: 'user-2' }), true);
    assert.equal(workItemPatchAffectsWorkbenchProjection({ planned_start_at: '2026-08-28T00:00:00Z' }), true);
    assert.equal(workItemPatchAffectsWorkbenchProjection({ planned_end_at: null }), true);
    assert.equal(workItemPatchAffectsWorkbenchProjection({ title: '更新后的任务标题' }), true);
    assert.equal(workItemPatchAffectsWorkbenchProjection({ estimate_days: 0 }), true);
});

test('description-only changes do not refresh workbench projections', () => {
    assert.equal(workItemPatchAffectsWorkbenchProjection({ description: '仅详情页展示的描述' }), false);
});

test('successful projected field patches invalidate workbench board and list caches', () => {
    const patchMutationSource = workItemsApiSource.match(
        /export function usePatchWorkItemMutation[\s\S]*?\nexport function useDeleteWorkItemMutation/,
    )?.[0] ?? '';

    assert.match(patchMutationSource, /workItemPatchAffectsWorkbenchProjection\(variables\.patch\)/);
    assert.match(patchMutationSource, /invalidateQueries\(\{ queryKey: \['workbench', 'board'\] \}\)/);
    assert.match(patchMutationSource, /invalidateQueries\(\{ queryKey: \['workbench', 'work-items'\] \}\)/);
});

test('patching schedule, status, assignee, or title refreshes task and requirement activity timelines', () => {
    const patchMutationSource = workItemsApiSource.match(
        /export function usePatchWorkItemMutation[\s\S]*?\nexport function useDeleteWorkItemMutation/,
    )?.[0] ?? '';
    assert.match(patchMutationSource, /const activityFields = \['planned_start_at', 'planned_end_at', 'status', 'assignee_user_id', 'assigneeUserId', 'title'\]/);
    assert.match(patchMutationSource, /scheduleActivityTimelineRefresh\(qc, 'task', variables\.id\)/);
    assert.match(patchMutationSource, /scheduleActivityTimelineRefresh\(qc, 'requirement', item\?\.requirementId\)/);
});

test('creating a task invalidates workbench board and list caches', () => {
    const createMutationSource = workItemsApiSource.match(
        /export function useCreateWorkItemMutation[\s\S]*?\nexport interface WorkItemSkillSummary/,
    )?.[0] ?? '';

    assert.match(createMutationSource, /invalidateQueries\(\{ queryKey: \['workbench', 'board'\] \}\)/);
    assert.match(createMutationSource, /invalidateQueries\(\{ queryKey: \['workbench', 'work-items'\] \}\)/);
});

test('deleting a task invalidates workbench board and list caches', () => {
    const deleteMutationSource = workItemsApiSource.match(
        /export function useDeleteWorkItemMutation[\s\S]*$/,
    )?.[0] ?? '';

    assert.match(deleteMutationSource, /invalidateQueries\(\{ queryKey: \['workbench', 'board'\] \}\)/);
    assert.match(deleteMutationSource, /invalidateQueries\(\{ queryKey: \['workbench', 'work-items'\] \}\)/);
});

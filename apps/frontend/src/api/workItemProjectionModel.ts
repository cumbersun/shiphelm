import type { PatchWorkItemPayload } from '@/types/requirementWorkflow';

const WORKBENCH_WORK_ITEM_PROJECTION_FIELDS: ReadonlySet<keyof PatchWorkItemPayload> = new Set([
    'status',
    'assignee_user_id',
    'planned_start_at',
    'planned_end_at',
    'title',
    'estimate_days',
]);

export function workItemPatchAffectsWorkbenchProjection(patch: PatchWorkItemPayload) {
    return Object.keys(patch).some((field) => WORKBENCH_WORK_ITEM_PROJECTION_FIELDS.has(field as keyof PatchWorkItemPayload));
}

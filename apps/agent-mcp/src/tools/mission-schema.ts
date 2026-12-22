import { z } from 'zod';

// 与前端 Mission API 共用返回字段；MCP 不保存任务状态。
export const missionResult = z.object({
    id: z.string().uuid(), spaceId: z.string().uuid(), missionNo: z.string(),
    title: z.string(), description: z.string(), priority: z.enum(['P0', 'P1', 'P2', 'P3']),
    status: z.enum(['pending', 'in_progress', 'completed']), iterationId: z.string(),
    assigneeUserId: z.string(), estimateDays: z.number().nullable(),
    plannedStartAt: z.string().nullable(), plannedEndAt: z.string().nullable(),
    startedAt: z.string().nullable(), completedAt: z.string().nullable(),
    businesses: z.array(z.object({ businessId: z.string(), businessType: z.enum(['LEAD', 'COLLABORATION']) })),
    members: z.array(z.object({ userId: z.string(), memberType: z.string(), username: z.string().optional() }).passthrough()),
    creator: z.object({}).passthrough(), createdBy: z.string(), updatedBy: z.string(),
    createdAt: z.string(), updatedAt: z.string(), url: z.string().optional(),
    version: z.string().optional(), allowed_actions: z.array(z.enum(['update','delete'])).optional(),
    allowed_status_transitions: z.array(z.string()).optional(), field_rules: z.record(z.unknown()).optional(),
    blocked_reasons: z.record(z.string()).optional(), side_effects: z.record(z.unknown()).optional(),
    documents: z.array(z.record(z.unknown())).optional(),
});
export const missionListResult = z.object({
    items: z.array(z.record(z.unknown())), total: z.number().int().optional(),
    has_more: z.boolean().optional(), next_cursor: z.string().optional(),
    summary: z.record(z.unknown()).optional(), statistics_fields: z.array(z.record(z.unknown())).optional(),
    scope: z.record(z.unknown()).optional(), as_of: z.string().optional(),
});
export const missionDeleteResult = z.object({ id: z.string().uuid(), missionNo: z.string(), deleted: z.literal(true) });
export type Mission = z.infer<typeof missionResult>;

import { z } from 'zod';

// The native query engine validates fields, operators and nested conditions for the entity.
export const pageFilter = z.object({
    field: z.string().optional(),
    operator: z.string().optional(),
    dicts: z.record(z.string(), z.string()).optional(),
    value: z.unknown().optional(),
    logic: z.string().optional(),
    children: z.array(z.record(z.string(), z.unknown())).optional(),
}).strict();
export const effectiveViewInput = z.object({
    filter: pageFilter,
    sort: z.array(z.object({ key: z.string(), direction: z.enum(['asc', 'desc']) }).strict()),
    group_by: z.array(z.string()),
}).strict();

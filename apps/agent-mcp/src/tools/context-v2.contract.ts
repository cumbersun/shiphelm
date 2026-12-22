import { z, type ZodRawShape, type ZodTypeAny } from 'zod';
import {
    contextV1ToolOutputSchema,
    toContextV1ToolResult,
} from './context-v1.contract';

export const CONTEXT_V2_SCOPE_TYPES = [
    'workspace',
    'business',
    'space',
    'project',
    'requirement',
    'bug',
    'phase',
    'node',
    'work_item',
    'requirement_task',
] as const;

export const CONTEXT_V2_OBJECT_TYPES = [
    'project',
    'requirement',
    'bug',
    'phase',
    'node',
    'work_item',
    'requirement_task',
    'document',
    'external_file',
    'artifact',
    'comment',
] as const;

const nonEmptyString = z.string().trim().min(1);
const opaqueId = nonEmptyString.max(256).refine(
    (value) => !/[\u0000-\u001f\u007f-\u009f]/u.test(value),
    'must not contain control characters',
);

const scope = z.object({
    object_type: z.enum(CONTEXT_V2_SCOPE_TYPES),
    object_id: nonEmptyString,
}).strict().superRefine((value, context) => {
    if (value.object_type === 'workspace') {
        if (value.object_id !== 'current') {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['object_id'],
                message: 'workspace object_id must be current',
            });
        }
        return;
    }
    if (value.object_type === 'work_item') {
        if (!opaqueId.safeParse(value.object_id).success) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['object_id'],
                message: 'work_item object_id must be a valid opaque ID',
            });
        }
        return;
    }
    if (!z.string().uuid().safeParse(value.object_id).success) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['object_id'],
            message: `${value.object_type} object_id must be a UUID`,
        });
    }
});

const source = z.object({
    object_type: z.enum(CONTEXT_V2_OBJECT_TYPES),
    object_id: opaqueId,
}).strict();

const filters = z.object({
    object_types: z.array(z.enum(CONTEXT_V2_OBJECT_TYPES)).min(1).max(CONTEXT_V2_OBJECT_TYPES.length).optional(),
    statuses: z.array(nonEmptyString.max(128)).max(50).optional(),
    assignee: nonEmptyString.max(256).optional(),
    created_at_from: z.string().datetime({ offset: true }).optional(),
    created_at_to: z.string().datetime({ offset: true }).optional(),
}).strict().optional();

export const contextV2SearchInputShape = {
    query: z.string().trim().min(1).max(500),
    query_variants: z.array(z.string().trim().min(1).max(200)).max(5).optional(),
    scope,
    sources: z.array(source).max(20).optional(),
    filters,
    limit: z.number().int().min(1).max(20).optional(),
    cursor: z.string().regex(/^scur2_/).nullable().optional(),
} satisfies ZodRawShape;

export const contextV2SearchInput = z.object(contextV2SearchInputShape).strict()
    .superRefine((value, context) => {
        const sourceKeys = value.sources?.map((item) => `${item.object_type}\u0000${item.object_id}`) ?? [];
        if (new Set(sourceKeys).size !== sourceKeys.length) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['sources'],
                message: 'sources must not contain duplicate references',
            });
        }
        const objectTypes = value.filters?.object_types;
        const hasStructuredObjectFilter = (value.filters?.statuses?.length ?? 0) > 0
            || value.filters?.assignee !== undefined;
        if (hasStructuredObjectFilter && objectTypes?.length !== 1) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['filters', 'object_types'],
                message: 'statuses or assignee require exactly one object type',
            });
        }
        const from = value.filters?.created_at_from;
        const to = value.filters?.created_at_to;
        if (from && to && Date.parse(from) >= Date.parse(to)) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['filters', 'created_at_to'],
                message: 'created_at_to must be later than created_at_from',
            });
        }
    });

export const contextV2ReadInputShape = {
    evidence_handle: z.string().regex(/^evh2_/),
    range: z.object({
        start_line: z.number().int().min(1),
        end_line: z.number().int().min(1),
    }).strict(),
} satisfies ZodRawShape;

export const contextV2ReadInput = z.object(contextV2ReadInputShape).strict()
    .superRefine((value, context) => {
        if (value.range.end_line < value.range.start_line) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['range', 'end_line'],
                message: 'end_line must be greater than or equal to start_line',
            });
        } else if (value.range.end_line - value.range.start_line + 1 > 100) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['range'],
                message: 'range must contain at most 100 lines',
            });
        }
    });

const contextV2SearchHit = z.object({
    object_type: z.enum(CONTEXT_V2_OBJECT_TYPES),
    object_id: nonEmptyString,
    // 命中对象的可读编号（ART-123 / WI-123 / REQ-123 / BUG-123），取不到就不出现。
    // 本 schema 是 .strict()：后端加了这个键而这里不声明，整个 context.search 会
    // 因契约校验失败而报错——不是静默剥掉。改后端返回体时这里必须同步。
    object_no: z.string().min(1).optional(),
    title: z.string(),
    path_text: z.string(),
    snippet: nonEmptyString,
    start_line: z.number().int().min(1),
    end_line: z.number().int().min(1),
    evidence_handle: z.string().regex(/^evh2_/),
}).strict().refine((value) => value.end_line >= value.start_line, {
    message: 'end_line must be greater than or equal to start_line',
    path: ['end_line'],
});

export const contextV2SearchResult = z.object({
    hits: z.array(contextV2SearchHit),
    next_cursor: z.string().regex(/^scur2_/).nullable(),
}).strict();

export const contextV2ReadResult = z.object({
    evidence_handle: z.string().regex(/^evh2_/),
    content: z.string(),
}).strict();

export function contextV2ToolOutputSchema(resultSchema: ZodTypeAny): ZodTypeAny {
    return contextV1ToolOutputSchema(resultSchema);
}

export const toContextV2ToolResult = toContextV1ToolResult;

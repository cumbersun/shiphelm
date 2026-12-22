import { Logger } from '@nestjs/common';
import { z, type ZodRawShape, type ZodTypeAny } from 'zod';
import { formatContractViolation } from '../observability/contract-log';
import type { McpToolResult } from './mcp-tool.interface';
import { internalFailure, succeeded, toToolResult } from './result';
import { publicJsonValue } from './write-result-contract';

export const CONTEXT_V1_BROWSE_SCOPE_TYPES = [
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

export const CONTEXT_V1_READ_TARGET_TYPES = [
    'business',
    'space',
    'project',
    'requirement',
    'bug',
    'phase',
    'node',
    'document',
    'external_file',
    'artifact',
    'comment',
] as const;

export const CONTEXT_V1_BROWSE_ITEM_TYPES = [
    'document',
    'external_file',
    'artifact',
    'comment',
] as const;

const uuid = z.string().uuid();
const nonEmptyString = z.string().trim().min(1);
const opaqueId = nonEmptyString.max(256).refine(
    (value) => !/[\u0000-\u001f\u007f-\u009f]/u.test(value),
    'must not contain control characters',
);

const browseScope = z.object({
    object_type: z.enum(CONTEXT_V1_BROWSE_SCOPE_TYPES),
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
    if (!uuid.safeParse(value.object_id).success) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['object_id'],
            message: `${value.object_type} object_id must be a UUID`,
        });
    }
});

const readTarget = z.object({
    object_type: z.enum(CONTEXT_V1_READ_TARGET_TYPES),
    object_id: nonEmptyString,
}).strict().superRefine((value, context) => {
    const prefixes: Partial<Record<typeof CONTEXT_V1_READ_TARGET_TYPES[number], string>> = {
        document: 'document:',
        external_file: 'requirement_asset:',
        artifact: 'artifact:',
        comment: 'comment:',
    };
    const prefix = prefixes[value.object_type];
    if (!prefix) {
        if (!uuid.safeParse(value.object_id).success) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: ['object_id'],
                message: `${value.object_type} object_id must be a UUID`,
            });
        }
        return;
    }
    if (!value.object_id.startsWith(prefix)) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['object_id'],
            message: `${value.object_type} object_id must use ${prefix} prefix`,
        });
        return;
    }
    const rawId = value.object_id.slice(prefix.length);
    const valid = value.object_type === 'document'
        ? opaqueId.safeParse(rawId).success
        : uuid.safeParse(rawId).success;
    if (!valid) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['object_id'],
            message: `${value.object_type} object_id suffix is invalid`,
        });
    }
});

const nullableBrowseCursor = z.union([
    z.literal(''),
    z.string().regex(/^bcur1_/),
]).nullable().optional();

const nullableReadCursor = z.union([
    z.literal(''),
    z.string().regex(/^rcur1_/),
]).nullable().optional();

export const contextV1BrowseInputShape = {
    scope: browseScope,
    filters: z.object({
        object_types: z.array(z.enum(CONTEXT_V1_BROWSE_ITEM_TYPES)).min(1),
    }).strict().optional(),
    limit: z.number().int().min(1).max(50).optional(),
    cursor: nullableBrowseCursor,
} satisfies ZodRawShape;

export const contextV1BrowseInput = z.object(contextV1BrowseInputShape).strict();

export const contextV1ReadInputShape = {
    target: readTarget.optional(),
    cursor: nullableReadCursor,
} satisfies ZodRawShape;

export const contextV1ReadInput = z.object(contextV1ReadInputShape).strict()
    .superRefine((value, context) => {
        const hasCursor = typeof value.cursor === 'string' && value.cursor.length > 0;
        if (hasCursor === (value.target !== undefined)) {
            context.addIssue({
                code: z.ZodIssueCode.custom,
                path: hasCursor ? ['target'] : ['cursor'],
                message: hasCursor
                    ? 'target and cursor cannot be supplied together'
                    : 'provide target for the first page or cursor for a continuation page',
            });
        }
    });

const contextObjectRef = z.object({
    object_type: nonEmptyString,
    object_id: nonEmptyString,
    title: z.string(),
}).strict();

const contextV1BrowseResponse = z.object({
    scope: contextObjectRef,
    items: z.array(z.object({
        object_type: z.enum(CONTEXT_V1_BROWSE_ITEM_TYPES),
        object_id: nonEmptyString,
        title: z.string(),
        description_preview: z.string().nullable(),
        path: z.array(contextObjectRef),
        path_text: z.string(),
        status: z.string().optional(),
        document_type: z.string().optional(),
        format: z.string().optional(),
        updated_at: z.string(),
    }).strict()),
    page: z.object({
        limit: z.number().int().min(1).max(50),
        returned_count: z.number().int().nonnegative(),
        has_more: z.boolean(),
        next_cursor: z.string().regex(/^bcur1_/).nullable(),
    }).strict(),
}).strict().superRefine((value, context) => {
    if (value.page.returned_count !== value.items.length) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['page', 'returned_count'],
            message: 'returned_count must equal items.length',
        });
    }
    if (value.page.has_more !== (value.page.next_cursor !== null)) {
        context.addIssue({
            code: z.ZodIssueCode.custom,
            path: ['page', 'next_cursor'],
            message: 'has_more and next_cursor must agree',
        });
    }
});

const contextV1ReadResponse = z.object({
    target: z.object({
        object_type: z.enum(CONTEXT_V1_READ_TARGET_TYPES),
        object_id: nonEmptyString,
        title: z.string(),
        revision: z.string(),
        content_type: z.string(),
    }).strict(),
    content: z.string(),
    next_cursor: z.string().regex(/^rcur1_/).nullable(),
}).strict();

// Backend intentionally returns data=[] for both object-not-found and object-level
// permission denial. Keep that indistinguishable success contract in both tools.
const hiddenObjectResult = z.array(z.never()).length(0);

export const contextV1BrowseResult = z.union([
    contextV1BrowseResponse,
    hiddenObjectResult,
]);

export const contextV1ReadResult = z.union([
    contextV1ReadResponse,
    hiddenObjectResult,
]);

const contextPublicError = z.object({
    code: z.string(),
    message: z.string(),
    details: publicJsonValue,
}).strict();

/** Context V1 不允许 Backend 未声明字段穿过 MCP 契约。 */
export function contextV1ToolOutputSchema(resultSchema: ZodTypeAny): ZodTypeAny {
    return z.object({
        ok: z.boolean(),
        status: z.enum(['succeeded', 'failed']),
        result: z.union([resultSchema, z.null()]),
        error: contextPublicError.nullable(),
    }).strict();
}

const contractLogger = new Logger('BackendContract');

export function toContextV1ToolResult(
    schema: ZodTypeAny,
    value: unknown,
    tool: string,
    matchesRequest?: (result: unknown) => boolean,
): McpToolResult {
    const parsed = schema.safeParse(value);
    const correlated = parsed.success && (!matchesRequest || matchesRequest(parsed.data));
    if (parsed.success && correlated) {
        // Return parsed.data, not the original object, so undeclared fields can
        // never enter structuredContent or its mirrored text block.
        return toToolResult(succeeded(parsed.data));
    }
    try {
        if (parsed.success) {
            contractLogger.warn(`read_result target mismatch tool=${tool}`);
        } else {
            contractLogger.warn(formatContractViolation('read_result', tool, parsed.error.issues));
        }
    } catch {
        // Contract diagnostics must never change the public MCP result.
    }
    // Do not echo unrecognized backend field names or values through the MCP
    // error envelope; detailed contract diagnostics remain in the safe server log.
    return toToolResult(internalFailure(
        new Error('backend response contract validation failed'),
    ));
}

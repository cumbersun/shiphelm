import { ZodError } from 'zod';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpToolResult } from './mcp-tool.interface';
import {
    sanitizeBackendWriteEnvelope,
    writeResultMatchesRequest,
} from './write-result-contract';

export interface McpEnvelope<T = unknown> {
    ok: boolean;
    status: 'succeeded' | 'failed';
    action_id?: string;
    result: T | null;
    result_ref?: string;
    error: { code: string; message: string; details: unknown } | null;
    change_records?: Array<{ field: string; before: unknown; after: unknown }>;
    next_chips?: Array<{ type: string; label: string; payload: Record<string, unknown> }>;
    /**
     * T56-P1-1：对齐 MCP 官方 tasks 扩展（MRTR 模式）的 resultType 语义，纯 additive——
     * 只在"这不是失败，是需要用户先补充信息/确认再重试"的场景才设为 'input_required'
     * （目前唯一的例子是写前确认票，见 write-confirmation.service.ts 的 confirmationRequired）；
     * 省略即视为 'complete'。这是给客户端一个机器可判别的字段，之前完全靠 error.code 是不是
     * 那个特定的 CONFIRM_REQUIRED 字符串来猜——不识别这个字符串的客户端只能读 message 文字猜，
     * 加这个字段不删不改现有 error.code，向后兼容。
     */
    resultType?: 'complete' | 'input_required';
}

export function succeeded<T>(result: T, actionId?: string): McpEnvelope<T> {
    return {
        ok: true,
        status: 'succeeded',
        ...(actionId ? {
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
        } : {}),
        result,
        error: null,
    };
}

export function internalFailure(cause?: unknown): McpEnvelope {
    const diagnostics = internalErrorDiagnostics(cause);
    return {
        ok: false,
        status: 'failed',
        result: null,
        error: {
            code: 'INTERNAL_ERROR',
            message: diagnostics.message,
            details: diagnostics.details,
        },
    };
}

function internalErrorDiagnostics(cause: unknown): { message: string; details: unknown } {
    if (cause instanceof ZodError) {
        return {
            message: 'backend response contract validation failed',
            details: cause.issues,
        };
    }
    if (cause instanceof Error) {
        return {
            message: cause.message.trim() || cause.name || 'platform request failed',
            details: { name: cause.name || 'Error' },
        };
    }
    if (cause !== undefined && cause !== null) {
        const message = String(cause).trim();
        return {
            message: message || 'platform request failed',
            details: { type: typeof cause },
        };
    }
    return { message: 'platform request failed', details: null };
}

/**
 * 工具执行超过 MCP_TOOL_TIMEOUT_MS。
 *
 * 只表示「我们不再等它」——工具体可能仍在后台跑完（工具不一定尊重 AbortSignal），
 * 所以措辞是"未在限定时间内返回"，不是"已取消"，免得让模型以为写操作一定没发生。
 */
export function toolTimedOut(tool: string, timeoutMs: number): McpEnvelope {
    return {
        ok: false,
        status: 'failed',
        result: null,
        error: {
            code: 'TOOL_TIMEOUT',
            message: `tool did not return within ${timeoutMs}ms; it may still be running`,
            details: { tool, timeout_ms: timeoutMs },
        },
    };
}

/** 最终双字段 MCP 结果超过传输上限；写动作保留 action 引用供安全回查。 */
export function responseTooLarge(result?: McpToolResult): McpEnvelope {
    const structured = result?.structuredContent;
    const actionId = typeof structured?.action_id === 'string'
        ? structured.action_id
        : undefined;
    const resultRef = typeof structured?.result_ref === 'string'
        ? structured.result_ref
        : actionId
            ? `/api/agent/actions/${actionId}/result`
            : undefined;
    return {
        ok: false,
        status: 'failed',
        ...(actionId ? { action_id: actionId } : {}),
        result: null,
        ...(resultRef ? { result_ref: resultRef } : {}),
        error: {
            code: 'RESPONSE_TOO_LARGE',
            message: 'tool result exceeds the configured response limit',
            details: null,
        },
    };
}

/** 最终写请求已发出但响应无法确认时，保留动作引用供调用方主动回查。 */
export function deliveryStatusUnknown(actionId: string): McpEnvelope {
    return {
        ok: false,
        status: 'failed',
        action_id: actionId,
        result: null,
        result_ref: `/api/agent/actions/${actionId}/result`,
        error: {
            code: 'DELIVERY_STATUS_UNKNOWN',
            message: 'action result is temporarily unavailable; query codrive.action.result',
            details: null,
        },
    };
}

/** 已确认落库的动作结果损坏时不再提示调用方无限重试相同查询。 */
export function storedActionResultUnavailable(actionId: string): McpEnvelope {
    return {
        ok: false,
        status: 'failed',
        action_id: actionId,
        result: null,
        result_ref: `/api/agent/actions/${actionId}/result`,
        error: {
            code: 'INTERNAL_ERROR',
            message: 'stored action result is unavailable',
            details: null,
        },
    };
}

export function fromAgentApiError(error: AgentApiError): McpEnvelope {
    const actionReferenceIsSafe = !!error.actionId;
    return {
        ok: false,
        status: 'failed',
        ...(actionReferenceIsSafe ? {
            action_id: error.actionId,
            result_ref: `/api/agent/actions/${error.actionId}/result`,
        } : {}),
        result: null,
        error: {
            code: error.code,
            message: error.message,
            details: error.details,
        },
    };
}

type SchemaLike = {
    shape?: Record<string, unknown>;
    _def?: {
        innerType?: unknown;
        type?: unknown;
        discriminator?: string;
        optionsMap?: Map<unknown, unknown>;
        options?: unknown[];
    };
};

/** 解包 optional/nullable/default 等外层包装，拿到里面的 ZodObject。 */
function unwrapSchema(schema: unknown): SchemaLike | undefined {
    let current = schema as SchemaLike | undefined;
    while (current?._def?.innerType) current = current._def.innerType as SchemaLike;
    return current;
}

/**
 * T56-P1-2：discriminatedUnion/union 字段（如 save-bug 的 assignee_change/watcher_change）
 * 本身没有 `.shape`，走到这里之前的 allowedKeysAt 会直接放弃、返回 undefined——模型在这类
 * 字段内部传错键名时报错拿不到 allowed_keys，跟 T26 修的问题是同一条病灶、只是换了个触发点。
 * 优先用原始入参在判别字段上的真实值精确定位分支（discriminatedUnion 用 optionsMap 查）；
 * 拿不到判别值（未传 rawValue，或是非 discriminated 的普通 union）时，退化为"所有分支的键名
 * 取并集"——精度打个折（可能把只属于别的分支的键也报成合法），但比完全报不出来强。
 */
function resolveUnionBranch(union: SchemaLike, rawValueAtPath: unknown): SchemaLike | undefined {
    const { discriminator, optionsMap, options } = union._def ?? {};
    if (discriminator && optionsMap && rawValueAtPath && typeof rawValueAtPath === 'object' && !Array.isArray(rawValueAtPath)) {
        const discriminatorValue = (rawValueAtPath as Record<string, unknown>)[discriminator];
        const matched = optionsMap.get(discriminatorValue);
        if (matched) return unwrapSchema(matched);
    }
    if (!options?.length) return undefined;
    const mergedShape: Record<string, unknown> = {};
    for (const option of options) {
        const branch = unwrapSchema(option);
        if (branch?.shape) Object.assign(mergedShape, branch.shape);
    }
    return Object.keys(mergedShape).length > 0 ? { shape: mergedShape } : undefined;
}

/** schema 若是 union/discriminatedUnion（有 `_def.options`），换成一个具体分支（或所有分支键名并集）再往下走；否则原样返回。 */
function resolveIfUnion(schema: SchemaLike | undefined, rawValueAtPath: unknown): SchemaLike | undefined {
    if (!schema?._def?.options) return schema;
    return resolveUnionBranch(schema, rawValueAtPath);
}

/**
 * 取 issue.path 指向的那层对象的合法键；path 里的数字下标会走 ZodArray 的元素 schema；取不到返回 undefined。
 * rawValue 是本次调用实际传入的原始参数（未经校验），仅用于在 union/discriminatedUnion 分支判定时
 * 读判别字段的真实值——不传时 union 场景退化为"分支键名并集"，其余场景完全不受影响。
 */
function allowedKeysAt(schema: unknown, path: ReadonlyArray<string | number>, rawValue?: unknown): string[] | undefined {
    let current = resolveIfUnion(unwrapSchema(schema), rawValue);
    let value = rawValue;
    for (const segment of path) {
        if (typeof segment === 'number') {
            value = Array.isArray(value) ? value[segment] : undefined;
            current = resolveIfUnion(unwrapSchema(current?._def?.type), value);
            continue;
        }
        if (!current?.shape) return undefined;
        value = value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>)[segment] : undefined;
        current = resolveIfUnion(unwrapSchema(current.shape[segment]), value);
    }
    return current?.shape ? Object.keys(current.shape) : undefined;
}

/**
 * 同一改名的另一半：save 工具在模型层 parse 通过后，会再用 wire 层的 legacy schema（字段仍叫
 * description）校验一次。那一层报出来的 issue（"description Required"、allowed_keys 里的 description）
 * 若原样返回，模型会看到一个它 schema 里根本不存在的字段名，然后照着补一个 description 又被拒。
 * 传 infoKey 时把 issue.path 与 allowed_keys 里的 wire 名换回模型可见名。
 */
function remapWireDescription<T extends { path: (string | number)[]; allowed_keys?: string[] }>(issue: T, infoKey: string): T {
    const path = issue.path.map((seg, i) => (i === issue.path.length - 1 && seg === 'description' ? infoKey : seg));
    const allowedKeys = issue.allowed_keys?.map((k) => (k === 'description' ? infoKey : k));
    return { ...issue, path, ...(allowedKeys ? { allowed_keys: allowedKeys } : {}) };
}

export interface ValidationErrorOptions {
    /** 该工具模型可见的描述正文字段名（如 bug_info）；给了就把 wire 层 description 的 issue 换回这个名字。 */
    infoKey?: string;
}

/**
 * T26：strict schema 的 unrecognized_keys 只报"多了哪个键"，不报"允许哪些键"，模型只能继续猜。
 * 传入 schema 时给这类 issue 补 allowed_keys，让报错自带正确参数名。
 * rawArgs（T56-P1-2 新增，可选）：本次调用的原始入参，用于精确解析 union/discriminatedUnion
 * 字段（如 save-bug 的 assignee_change）内部的 allowed_keys；不传不影响任何既有行为。
 * options.infoKey（2026-09-07 新增，可选）：见 remapWireDescription。
 */
export function fromValidationError(error: ZodError, schema?: unknown, rawArgs?: unknown, options: ValidationErrorOptions = {}): McpEnvelope {
    // 2026-09-07 复盘：这里原来还补过一句"该用哪个 *_info 字段"的提示，专门对付模型传旧名
    // description 的 unrecognized_keys 报错。删掉了——@modelcontextprotocol/sdk 的
    // McpServer.validateToolInput()（dist/esm/server/mcp.js validateToolInput，用的正是我们
    // 注册时那份 tool.inputSchema）在请求送到这里之前就已经用同一份 schema 校验过一遍，
    // description 从改名那一刻起就不在任何工具的 schema 里，所以这个 issue 永远无法在这里
    // 产生、这句提示永远没有机会被模型看到，是活不到运行时的死代码，留着只会误导以后的人
    // 以为这里还有一道防线。真正兜底的是 schema 本身：模型传 description 会在 SDK 层被挡下，
    // 报错是 SDK 自己拼的通用文案，不经过这个函数。
    const enriched = schema
        ? error.issues.map((issue) => {
            if (issue.code !== 'unrecognized_keys') return issue;
            return { ...issue, allowed_keys: allowedKeysAt(schema, issue.path, rawArgs) };
        })
        : error.issues;
    const details = options.infoKey
        ? enriched.map((issue) => remapWireDescription(issue as typeof issue & { allowed_keys?: string[] }, options.infoKey!))
        : enriched;
    return {
        ok: false,
        status: 'failed',
        result: null,
        error: {
            code: 'VALIDATION_FAILED',
            message: 'MCP 工具参数校验失败',
            details,
        },
    };
}

export function toToolResult<T>(envelope: McpEnvelope<T>): McpToolResult {
    const normalized: McpEnvelope<T> = { ...envelope };
    if (normalized.next_chips?.length === 0) delete normalized.next_chips;
    if (!normalized.ok && normalized.change_records?.length === 0) delete normalized.change_records;
    return {
        content: [{ type: 'text', text: JSON.stringify(normalized) }],
        structuredContent: normalized as unknown as Record<string, unknown>,
        ...(normalized.ok ? {} : { isError: true }),
    };
}

export function isMcpEnvelope(value: unknown): value is McpEnvelope {
    if (!value || typeof value !== 'object') return false;
    const candidate = value as Partial<McpEnvelope>;
    const errorIsValid = candidate.error === null || (
        !!candidate.error
        && typeof candidate.error === 'object'
        && typeof candidate.error.code === 'string'
        && typeof candidate.error.message === 'string'
        && Object.prototype.hasOwnProperty.call(candidate.error, 'details')
    );
    return typeof candidate.ok === 'boolean'
        && (candidate.status === 'succeeded' || candidate.status === 'failed')
        && candidate.ok === (candidate.status === 'succeeded')
        && ((candidate.ok && candidate.error === null) || (!candidate.ok && candidate.error !== null))
        && errorIsValid
        && (candidate.action_id === undefined || typeof candidate.action_id === 'string')
        && (candidate.result_ref === undefined || typeof candidate.result_ref === 'string')
        && (candidate.change_records === undefined || isChangeRecords(candidate.change_records))
        && (candidate.next_chips === undefined || isNextChips(candidate.next_chips))
        && Object.prototype.hasOwnProperty.call(candidate, 'result')
        && Object.prototype.hasOwnProperty.call(candidate, 'error');
}

export function toBackendWriteToolResult(
    value: unknown,
    expectedActionId: string,
    tool?: string,
    malformed = deliveryStatusUnknown,
    expectedRequest?: { target: { type: string; id: string }; arguments: Record<string, unknown> },
): McpToolResult {
    const resultMatchesRequest = !isMcpEnvelope(value)
        || value.result === null
        || !expectedRequest
        || writeResultMatchesRequest(tool, value.result, expectedRequest);
    if (!isMcpEnvelope(value)
        || value.action_id !== expectedActionId
        || value.result_ref !== `/api/agent/actions/${expectedActionId}/result`
        || (value.ok && !isChangeRecords(value.change_records))
        || (value.ok && !resultMatchesRequest)) {
        return toToolResult(malformed(expectedActionId));
    }
    // A 2xx final envelope is correlated with the server-generated action id
    // and exact result_ref above, so its action reference is safe for both
    // succeeded and failed terminal results.
    // 失败动作已经由 action_id/result_ref 确认为终态。附带 result 若与请求不匹配，
    // 只丢弃不可信 result，不覆盖后端返回的真实错误码、消息和 details。
    const candidate = !value.ok && !resultMatchesRequest
        ? { ...value, result: null }
        : value;
    const sanitized = sanitizeBackendWriteEnvelope(candidate, tool);
    return toToolResult(sanitized ?? malformed(expectedActionId));
}

function isChangeRecords(value: unknown): value is NonNullable<McpEnvelope['change_records']> {
    return Array.isArray(value) && value.every((record) => (
        !!record
        && typeof record === 'object'
        && !Array.isArray(record)
        && typeof (record as Record<string, unknown>).field === 'string'
        && Object.prototype.hasOwnProperty.call(record, 'before')
        && Object.prototype.hasOwnProperty.call(record, 'after')
    ));
}

function isNextChips(value: unknown): value is NonNullable<McpEnvelope['next_chips']> {
    return Array.isArray(value) && value.every((chip) => {
        if (!chip || typeof chip !== 'object' || Array.isArray(chip)) return false;
        const candidate = chip as Record<string, unknown>;
        return typeof candidate.type === 'string'
            && typeof candidate.label === 'string'
            && !!candidate.payload
            && typeof candidate.payload === 'object'
            && !Array.isArray(candidate.payload);
    });
}

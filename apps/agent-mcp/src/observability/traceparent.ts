import { randomBytes } from 'node:crypto';

/** 从入站 X-Traceparent 接上的这一跳。spanId 是 Agent MCP 自己的，不再是上一跳的。 */
export interface ContinuedTrace {
    traceId: string;
    spanId: string;
    flags: string;
}

const TRACEPARENT = /^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$/;

/**
 * 解析 Limen 模板头 X-Traceparent。trace id 保持不变，父 Span id 换成这一跳新生成的。
 * 格式不合法时返回 undefined，调用方按没有这条 trace 处理。
 */
export function continueTraceparent(header: string | undefined): ContinuedTrace | undefined {
    const match = TRACEPARENT.exec(header?.trim().toLowerCase() ?? '');
    if (!match) return undefined;
    const traceId = match[1];
    const parentSpanId = match[2];
    if (/^0+$/.test(traceId) || /^0+$/.test(parentSpanId)) return undefined;
    return {
        traceId,
        spanId: randomBytes(8).toString('hex'),
        flags: match[3],
    };
}

export function formatTraceparent(trace: ContinuedTrace): string {
    return `00-${trace.traceId}-${trace.spanId}-${trace.flags}`;
}

/**
 * 只有 32 位 trace id、没有上一跳 Span 时，仍写出一条 traceparent。
 * Go 的 OTel 只认这个头，单靠 X-Gate-Trace-Id 会另开一条 trace。
 */
export function continueTraceId(traceId: string | undefined): ContinuedTrace | undefined {
    const id = traceId?.trim().toLowerCase() ?? '';
    if (!/^[0-9a-f]{32}$/.test(id)) return undefined;
    return {
        traceId: id,
        spanId: randomBytes(8).toString('hex'),
        flags: '01',
    };
}

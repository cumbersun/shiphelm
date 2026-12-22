import {
  sanitizeActionId,
  sanitizeAgentPath,
  sanitizeClientId,
  sanitizeErrorCode,
  sanitizeErrorName,
  sanitizeTraceId,
} from './safe-log';

interface TraceInput {
  requestId: unknown;
  runId?: unknown;
  clientId: unknown;
  actionId?: unknown;
  errorCode?: unknown;
  rpcRequestId?: unknown;
}

export type ToolLogInput = TraceInput & {
  phase: 'start' | 'finish' | 'exception';
  tool: string;
  status?: 'succeeded' | 'failed' | 'exception' | 'input_required';
  durationMs?: number;
  errorName?: unknown;
  credentialId?: string;
  userId?: string;
  resultCount?: number;
};

export type BackendLogInput = TraceInput & {
  phase: 'start' | 'finish';
  method: 'GET' | 'POST' | 'PATCH' | 'DELETE';
  path: string;
  status?: 'succeeded' | 'failed' | 'unavailable';
  httpStatus?: number;
  durationMs?: number;
  larkMessageIdPresent?: boolean;
};

export function formatToolLog(input: ToolLogInput): string {
  const parts = [safeDisplay(input.tool)];
  if (input.phase === 'start') {
    parts.push('started');
  } else {
    parts.push('->', input.status ?? 'exception', `${safeDuration(input.durationMs)}ms`);
  }
  appendTrace(parts, input, input.phase === 'start');
  const errorName = input.phase === 'exception'
    ? sanitizeErrorName(input.errorName)
    : undefined;
  if (errorName) parts.push(`error=${errorName}`);
  if (input.credentialId) parts.push(`credential=${sanitizeTraceId(input.credentialId)}`);
  if (input.userId) parts.push(`recipient=${sanitizeTraceId(input.userId)}`);
  if (input.resultCount !== undefined) parts.push(`result_count=${Math.max(0, Math.trunc(input.resultCount))}`);
  return parts.join(' ');
}

export function formatBackendLog(input: BackendLogInput): string {
  const parts = [input.method, safeDisplay(sanitizeAgentPath(input.path))];
  if (input.phase === 'start') {
    parts.push('started');
  } else {
    parts.push('->');
    if (input.httpStatus !== undefined) parts.push(String(input.httpStatus));
    parts.push(input.status ?? 'unavailable', `${safeDuration(input.durationMs)}ms`);
  }
  appendTrace(parts, input, input.phase === 'start');
  if (input.larkMessageIdPresent !== undefined) {
    parts.push(`lark_message_id=${input.larkMessageIdPresent ? 'present' : 'absent'}`);
  }
  return parts.join(' ');
}

function appendTrace(parts: string[], input: TraceInput, includeClient: boolean): void {
  const requestId = sanitizeTraceId(input.requestId);
  const rpcRequestId = sanitizeTraceId(input.rpcRequestId);
  const runId = sanitizeTraceId(input.runId);
  const clientId = includeClient ? sanitizeClientId(input.clientId) : undefined;
  const actionId = sanitizeActionId(input.actionId);
  const errorCode = sanitizeErrorCode(input.errorCode);
  if (requestId) parts.push(`req=${requestId}`);
  if (rpcRequestId) parts.push(`rpc=${rpcRequestId}`);
  if (runId) parts.push(`run=${runId}`);
  if (clientId) parts.push(`client=${clientId}`);
  if (actionId) parts.push(`action=${actionId}`);
  if (errorCode) parts.push(`error=${errorCode}`);
}

function safeDuration(value: number | undefined): number {
  return Number.isFinite(value) ? Math.max(0, Math.trunc(value ?? 0)) : 0;
}

function safeDisplay(value: string): string {
  return /^[A-Za-z0-9/][A-Za-z0-9._:/-]*$/.test(value)
    ? value
    : JSON.stringify(value);
}

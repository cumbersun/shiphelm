import { ACTION_ID_PATTERN } from '../tools/action-id';
import { isStableAgentErrorCode } from '../backend/agent-api-error';

const SAFE_LOG_FIELD_KEYS = [
  'tool',
  'method',
  'path',
  'request_id',
  'run_id',
  'client_id',
  'action_id',
  'status',
  'http_status',
  'duration_ms',
  'error_code',
  'error_name',
] as const;

export type SafeLogFieldKey = typeof SAFE_LOG_FIELD_KEYS[number];

export type SafeLogValue = string | number | boolean | undefined;
export type SafeLogFields = Partial<Record<SafeLogFieldKey, SafeLogValue>>;

const SAFE_ID = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;
const REDACTED_AGENT_PATH = '/api/agent/:redacted';
const SAFE_LOG_FIELD_KEY_SET: ReadonlySet<string> = new Set(SAFE_LOG_FIELD_KEYS);

const BUILT_IN_ERROR_NAMES = new Set([
  'Error',
  'AggregateError',
  'EvalError',
  'RangeError',
  'ReferenceError',
  'SyntaxError',
  'TypeError',
  'URIError',
]);

const STATIC_AGENT_PATHS = new Set([
  '/api/agent/abee-todos',
  '/api/agent/abee-daily-summaries',
  '/api/agent/users:search',
  '/api/agent/entities:resolve',
  '/api/agent/requirements',
  '/api/agent/requirements:search',
  '/api/agent/projects',
  '/api/agent/projects:search',
  '/api/agent/templates:search',
  '/api/agent/spaces:search',
  '/api/agent/businesses:search',
  '/api/agent/work-items:search',
  '/api/agent/work-items',
  '/api/agent/bugs:search',
  '/api/agent/bugs',
  '/api/agent/notifications:urge',
  '/api/agent/audit-logs:search',
  '/api/agent/context/v1/browse',
  '/api/agent/context/v1/read',
  '/api/agent/context/v2/search',
  '/api/agent/context/v2/read',
]);

export function formatSafeLog(
  event: string,
  fields: SafeLogFields,
): string {
  const pairs = (Object.entries(fields) as Array<[SafeLogFieldKey, SafeLogValue]>)
    .filter((entry): entry is [SafeLogFieldKey, string | number | boolean] =>
      SAFE_LOG_FIELD_KEY_SET.has(entry[0])
      && entry[1] !== undefined
      && entry[1] !== '',
    )
    .map(([key, value]) => `${key}=${JSON.stringify(value)}`);
  return [event, ...pairs].join(' ');
}

export function sanitizeTraceId(value: unknown): string | undefined {
  return sanitizeBoundedId(value);
}

export function sanitizeClientId(value: unknown): string | undefined {
  return sanitizeBoundedId(value);
}

export function sanitizeActionId(value: unknown): string | undefined {
  return typeof value === 'string' && ACTION_ID_PATTERN.test(value) ? value : undefined;
}

/**
 * agent-mcp **自己**产生的稳定错误码（不来自后端，所以不在 STABLE_AGENT_ERROR_CODES 里）。
 *
 * 不列进来的后果不是"少一个标签"，而是这些失败在指标里**整类隐形**：
 * error_code 被 sanitize 成空串，与"不知道为什么失败"混成一坨。2026-09-21 pre 实测
 * 5 次写操作全部记成 `status="failed" error_code=""`。其中 CONFIRM_PARAMS_DRIFTED
 * 正是 2026-09-04 生产 description 漂移那次要查的码，TOOL_TIMEOUT 则是本批新加的
 * 超时机制自己的码——加了机制却看不见它触发，等于没加。
 *
 * 是**固定常量**，不是用户输入，基数封闭，可以安全进标签。
 */
const MCP_LOCAL_STABLE_ERROR_CODES = new Set([
  'CONFIRM_REQUIRED',
  'CONFIRM_PARAMS_DRIFTED',
  'CONFIRM_TOKEN_EXPIRED',
  'CONFIRM_TOKEN_ALREADY_USED',
  'CONFIRM_TOKEN_INVALID',
  'CONFIRM_TOKEN_TOOL_MISMATCH',
  'CONFIRM_TOKEN_USER_MISMATCH',
  'CONFIRM_BATCH_EXHAUSTED',
  'CONFIRM_UNIDENTIFIED_CALLER',
  'TOOL_TIMEOUT',
]);

export function sanitizeErrorCode(value: unknown): string | undefined {
  if (isStableAgentErrorCode(value)) return value;
  return typeof value === 'string' && MCP_LOCAL_STABLE_ERROR_CODES.has(value) ? value : undefined;
}

export function sanitizeErrorName(value: unknown): string {
  return typeof value === 'string' && BUILT_IN_ERROR_NAMES.has(value)
    ? value
    : 'UnknownError';
}

export function sanitizeAgentPath(path: string): string {
  const pathOnly = path.split(/[?#]/, 1)[0] ?? '';
  if (STATIC_AGENT_PATHS.has(pathOnly)) return pathOnly;

  let match = pathOnly.match(/^\/api\/agent\/requirements\/([^/]+)\/nodes\/([^/]+):complete$/);
  if (match) {
    return `/api/agent/requirements/${sanitizePathSegment(match[1])}/nodes/${sanitizePathSegment(match[2])}:complete`;
  }

  match = pathOnly.match(/^\/api\/agent\/requirements\/([^/]+)\/nodes:assign$/);
  if (match) {
    return `/api/agent/requirements/${sanitizePathSegment(match[1])}/nodes:assign`;
  }

  match = pathOnly.match(/^\/api\/agent\/requirements\/([^/]+)\/stages:advance$/);
  if (match) {
    return `/api/agent/requirements/${sanitizePathSegment(match[1])}/stages:advance`;
  }

  match = pathOnly.match(/^\/api\/agent\/requirements\/([^/]+)\/gates\/([^/]+):pass$/);
  if (match) {
    return `/api/agent/requirements/${sanitizePathSegment(match[1])}/gates/${sanitizePathSegment(match[2])}:pass`;
  }

  match = pathOnly.match(/^\/api\/agent\/requirements\/([^/]+)\/context$/);
  if (match) {
    return `/api/agent/requirements/${sanitizePathSegment(match[1])}/context`;
  }

  match = pathOnly.match(/^\/api\/agent\/artifacts\/([^/]+)$/);
  if (match) {
    return `/api/agent/artifacts/${sanitizePathSegment(match[1])}`;
  }

  match = pathOnly.match(/^\/api\/agent\/requirements\/([^/]+)$/);
  if (match) {
    return `/api/agent/requirements/${sanitizePathSegment(match[1])}`;
  }

  match = pathOnly.match(/^\/api\/agent\/projects\/([^/]+)$/);
  if (match) {
    return `/api/agent/projects/${sanitizePathSegment(match[1])}`;
  }

  match = pathOnly.match(/^\/api\/agent\/work-items\/([^/]+)$/);
  if (match) {
    return `/api/agent/work-items/${sanitizePathSegment(match[1])}`;
  }

  match = pathOnly.match(/^\/api\/agent\/bugs\/([^/]+)$/);
  if (match) {
    return `/api/agent/bugs/${sanitizePathSegment(match[1])}`;
  }

  match = pathOnly.match(/^\/api\/agent\/actions\/([^/]+)\/result$/);
  if (match) {
    return `/api/agent/actions/${sanitizeActionId(match[1]) ?? ':redacted'}/result`;
  }

  return REDACTED_AGENT_PATH;
}

function sanitizeBoundedId(value: unknown): string | undefined {
  return typeof value === 'string' && SAFE_ID.test(value) ? value : undefined;
}

function sanitizePathSegment(value: string): string {
  return sanitizeBoundedId(value) ?? ':redacted';
}

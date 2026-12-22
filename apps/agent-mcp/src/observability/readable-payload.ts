const REDACTED = '[REDACTED]';
const MAX_DEPTH = 6;
const MAX_ARRAY_ITEMS = 20;
const MAX_OBJECT_KEYS = 50;
const MAX_STRING_LENGTH = 1_000;
const MAX_OUTPUT_LENGTH = 8_000;

const SENSITIVE_KEYS = new Set([
  'authorization',
  'proxy_authorization',
  'cookie',
  'set_cookie',
  'password',
  'passwd',
  'secret',
  'client_secret',
  'token',
  'access_token',
  'refresh_token',
  'business_access_token',
  'confirm_token',
  'confirmation_token',
  'service_token',
  'api_key',
  'credential',
  'credentials',
  'private_key',
  'download_url',
  'upload_url',
  'signed_url',
  'base64_content',
]);

/** 将业务参数转换为可读、有限长且不包含常见凭证的缩进 JSON。 */
export function formatReadablePayload(value: unknown): string {
  let sanitized: unknown;
  try {
    sanitized = sanitizeValue(value, 0, new WeakSet<object>());
  } catch {
    sanitized = '[UNSERIALIZABLE]';
  }
  let output: string;
  try {
    output = JSON.stringify(sanitized, null, 2) ?? String(sanitized);
  } catch {
    output = '"[UNSERIALIZABLE]"';
  }
  if (output.length <= MAX_OUTPUT_LENGTH) return output;
  const omitted = output.length - MAX_OUTPUT_LENGTH;
  return `${output.slice(0, MAX_OUTPUT_LENGTH)}\n[TRUNCATED ${omitted} chars]`;
}

function sanitizeValue(
  value: unknown,
  depth: number,
  seen: WeakSet<object>,
  parentKey?: string,
): unknown {
  if (value === null || typeof value === 'boolean') return value;
  if (typeof value === 'number') return Number.isFinite(value) ? value : String(value);
  if (typeof value === 'string') return truncateString(redactSecretText(value));
  if (typeof value === 'bigint') return `${value}n`;
  if (typeof value === 'undefined') return '[UNDEFINED]';
  if (typeof value === 'symbol') return `[SYMBOL ${value.description ?? ''}]`;
  if (typeof value === 'function') return '[FUNCTION]';
  if (depth >= MAX_DEPTH) return '[MAX DEPTH]';
  if (!value || typeof value !== 'object') return String(value);
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? '[INVALID DATE]' : value.toISOString();
  if (seen.has(value)) return '[CIRCULAR]';

  seen.add(value);
  try {
    if (Array.isArray(value)) {
      const items = value.slice(0, MAX_ARRAY_ITEMS).map((item) =>
        sanitizeValue(item, depth + 1, seen, parentKey),
      );
      if (value.length > MAX_ARRAY_ITEMS) {
        items.push(`[TRUNCATED ${value.length - MAX_ARRAY_ITEMS} items]`);
      }
      return items;
    }

    const entries = Object.entries(value);
    const output: Record<string, unknown> = {};
    for (const [key, entryValue] of entries.slice(0, MAX_OBJECT_KEYS)) {
      output[key] = isSensitiveKey(key, parentKey)
        ? REDACTED
        : sanitizeValue(entryValue, depth + 1, seen, key);
    }
    if (entries.length > MAX_OBJECT_KEYS) {
      output['[TRUNCATED]'] = `${entries.length - MAX_OBJECT_KEYS} keys`;
    }
    return output;
  } finally {
    seen.delete(value);
  }
}

function isSensitiveKey(key: string, parentKey?: string): boolean {
  const normalized = normalizeKey(key);
  const normalizedParent = normalizeKey(parentKey ?? '');
  return (normalized === 'url' && (normalizedParent === 'download' || normalizedParent === 'upload_request'))
    || SENSITIVE_KEYS.has(normalized)
    // REQ-3560：预签名请求里的签名/凭证类 header（x-amz-signature、x-amz-credential 等）。
    // 它们和 URL 一样是临时 bearer secret，绝不能进日志、工具结果摘要或审计详情。
    || normalized.endsWith('_signature')
    || normalized === 'signature'
    || normalized.endsWith('_credential')
    || normalized.endsWith('_token')
    || normalized.endsWith('_secret')
    || normalized.endsWith('_password')
    || normalized.endsWith('_credential');
}

function normalizeKey(key: string): string {
  return key
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, '$1_$2')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '');
}

function redactSecretText(value: string): string {
  if (/(?:^|[_-])(secret|password|passwd|bearer)(?:[_-]|$)/i.test(value)) {
    return REDACTED;
  }
  return value
    .replace(/\bBearer\s+[^\s,;]+/gi, 'Bearer [REDACTED]')
    .replace(/\b((?:access|refresh|confirm(?:ation)?|service)[_-]?token|password|passwd|secret|api[_-]?key)\s*[:=]\s*[^\s,;]+/gi, '$1=[REDACTED]')
    .replace(/\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b/g, '[REDACTED JWT]');
}

function truncateString(value: string): string {
  if (value.length <= MAX_STRING_LENGTH) return value;
  return `${value.slice(0, MAX_STRING_LENGTH)}… [TRUNCATED ${value.length - MAX_STRING_LENGTH} chars]`;
}

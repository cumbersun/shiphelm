import type { ZodIssue } from 'zod';

type ContractBoundary = 'read_result';

/** 只输出 schema 路径和稳定错误码，不输出后端字段值或 Zod message。 */
export function formatContractViolation(
  boundary: ContractBoundary,
  tool: string,
  issues: ZodIssue[],
): string {
  const summary = issues.slice(0, 10).map((issue) => ({
    code: issue.code,
    path: issue.path.map(sanitizePathSegment).join('.'),
  }));
  return `backend.contract.invalid ${JSON.stringify({
    boundary,
    tool: /^codrive\.[a-z0-9_.]+$/.test(tool) ? tool : 'unknown',
    issue_count: issues.length,
    issues: summary,
  })}`;
}

function sanitizePathSegment(segment: string | number): string | number {
  if (typeof segment === 'number') return segment;
  return /^[A-Za-z_][A-Za-z0-9_]*$/.test(segment) ? segment : '*';
}

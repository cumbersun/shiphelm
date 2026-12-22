import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import { formatContractViolation } from './contract-log';

describe('formatContractViolation', () => {
  it('keeps schema metadata while excluding invalid values and record keys', () => {
    const secret = 'Bearer-secret-value';
    const parsed = z.object({
      requirements: z.record(z.string()),
    }).safeParse({ requirements: { 'requirement:secret-id': 1 }, secret });
    if (parsed.success) throw new Error('expected validation failure');

    const output = formatContractViolation('read_result', 'codrive.requirement.list', parsed.error.issues);

    expect(output).toContain('codrive.requirement.list');
    expect(output).toContain('requirements.*');
    expect(output).toContain('invalid_type');
    expect(output).not.toContain(secret);
    expect(output).not.toContain('secret-id');
  });
});

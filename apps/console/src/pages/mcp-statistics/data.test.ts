import { describe, expect, it } from 'vitest';
import { display, topGroups } from './data';

describe('MCP statistics presentation', () => {
    it('distinguishes an unverified zero from zero during complete collection', () => {
        expect(display({ calls: 0, complete: false }, 'calls')).toBe('—');
        expect(display({ calls: 0, complete: true }, 'calls')).toBe('0');
        expect(display({ objects: 0, complete: true, objects_complete: false }, 'objects')).toBe('—');
    });

    it('formats accumulated time and distinguishes partial samples, missing timing and a confirmed idle day', () => {
        expect(display({ total_duration_ms: 61020, calls: 3, timed: 3, complete: true }, 'total_duration_ms')).toBe('1 分 1 秒');
        expect(display({ total_duration_ms: 3250, calls: 3, timed: 2 }, 'total_duration_ms')).toBe('≥ 3.25 秒');
        expect(display({ total_duration_ms: 0, calls: 1, timed: 1, complete: true }, 'total_duration_ms')).toBe('0 秒');
        expect(display({ total_duration_ms: null, calls: 1, timed: 0, complete: true }, 'total_duration_ms')).toBe('—');
        expect(display({ total_duration_ms: null, calls: 0, complete: false }, 'total_duration_ms')).toBe('—');
        expect(display({ total_duration_ms: null, calls: 0, complete: true }, 'total_duration_ms')).toBe('0 秒');
    });

    it('shows zeros that the recorded calls already prove', () => {
        const row = { calls: 5, failures: 0, complete: false };
        expect(display(row, 'failures')).toBe('0');
        expect(display({ ...row, calls: 0 }, 'failures')).toBe('—');
        expect(display({ calls: 5, objects: 0, complete: false, objects_complete: false }, 'objects')).toBe('—');
        expect(display({ total_duration_ms: 3250, calls: 3, timed: 3, complete: false }, 'total_duration_ms')).toBe('3.25 秒');
    });

    it('groups the long tail without losing any count', () => {
        const rows = Array.from({ length: 33 }, (_, i) => ({ name: 'd' + i, calls: 40 - i }));
        const total = (items: typeof rows | ReturnType<typeof topGroups>) => items.reduce((n, r) => n + Number(r.calls), 0);
        const grouped = topGroups(rows, 'calls');
        expect(grouped).toHaveLength(8);
        expect(total(grouped)).toBe(total(rows));
        expect(topGroups(rows.slice(0, 8), 'calls')).toHaveLength(8);
        expect(topGroups([], 'calls')).toEqual([]);
    });

    it('names business domains in Chinese and keeps unknown ones readable', () => {
        expect(display({ domain: 'work_item' }, 'domain')).toBe('工作项');
        expect(display({ domain: 'brand_new' }, 'domain')).toBe('brand_new');
    });

    it('uses explicit outcomes for failure rate and current membership for adoption', () => {
        expect(display({ failures: 2, samples: 8, calls: 10 }, 'rate')).toBe('25.0%');
        expect(display({ failures: 0, samples: 0 }, 'rate')).toBe('—');
        expect(display({ members: 4, users: 2 }, 'usage')).toBe('50.0%');
    });

    it('shows only the field name when the audit has withheld the content', () => {
        expect(
            display({ field_changes: [{ field: 'bug.description', before: null, after: null }] }, 'field_changes'),
        ).toBe('描述已更新');
    });
});

import { describe, expect, it } from 'vitest';
import { readRange } from './shared';

describe('MCP statistics period', () => {
    const read = (search: string) => readRange(new URLSearchParams(search), '2026-12-03');
    it('reads presets and explicit days, and falls back to seven days for unusable input', () => {
        const week = { range: '7', from: '2026-11-27', to: '2026-12-03' };
        expect(read('')).toEqual(week);
        expect(read('range=30')).toEqual({ range: '30', from: '2026-11-04', to: '2026-12-03' });
        expect(read('from=2026-12-01&to=2026-12-02')).toEqual({ range: 'custom', from: '2026-12-01', to: '2026-12-02' });
        for (const bad of ['range=9999', 'from=2026-02-30&to=2026-03-01', 'from=x&to=y', 'from=2026-12-01', 'range=custom'])
            expect(read(bad)).toEqual(week);
    });
});

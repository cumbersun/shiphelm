import { expect, it } from 'vitest';
import { dateInputValue, dateInputToISO, formatDate } from './utils';
it('uses UTC+08 for list display and round-trips filter instants across day boundaries', () => {
    expect(formatDate('2026-11-15T20:35:42Z')).toBe('2026-11-16 04:35');
    expect(dateInputValue('2026-11-15T20:35:00Z')).toBe('2026-11-16T04:35');
    expect(dateInputToISO('2026-11-16T04:35')).toBe('2026-11-15T20:35:00.000Z');
    expect(formatDate('')).toBe('未知');
    expect(formatDate('bad')).toBe('未知');
    expect(dateInputValue('bad')).toBe('');
});

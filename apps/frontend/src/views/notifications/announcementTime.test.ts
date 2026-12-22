import { expect, it } from 'vitest';
import { formatAnnouncementTime } from './announcementTime';

it('shows fixed UTC+08 minutes without rounding seconds', () => {
    expect(formatAnnouncementTime('2026-11-27T06:38:59Z')).toBe('2026-11-27 14:38（UTC+08）');
    expect(formatAnnouncementTime('2026-11-27T14:38:59+08:00')).toBe('2026-11-27 14:38（UTC+08）');
});
it('handles date and year rollovers', () => {
    expect(formatAnnouncementTime('2026-12-31T16:01:01Z')).toBe('2027-01-01 00:01（UTC+08）');
});
it('handles missing or invalid publication timestamps', () => {
    expect(formatAnnouncementTime('')).toBe('未知');
    expect(formatAnnouncementTime('invalid')).toBe('未知');
});

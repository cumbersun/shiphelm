import { describe, expect, it } from 'vitest';
import { formatTaskRate, taskRateColor } from './taskDeliveryFormat';

describe('task delivery rates', () => {
    it('hides a zero denominator and colors the thresholds', () => {
        expect(formatTaskRate(null)).toBe('暂无数据');
        expect(formatTaskRate(0.875)).toBe('88%');
        expect(taskRateColor(0.9)).toContain('#12b886');
        expect(taskRateColor(0.8)).toContain('#f5a623');
        expect(taskRateColor(0.5)).toContain('#f04438');
        expect(taskRateColor(null)).toBeUndefined();
    });
});

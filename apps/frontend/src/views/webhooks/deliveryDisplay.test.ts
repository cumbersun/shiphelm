import { describe, expect, it } from 'vitest';
import { deliveryChangeSummary, deliveryStatusLine, formatDeliveryTime } from './deliveryDisplay';

describe('deliveryStatusLine', () => {
    it('有变更前就写从→到，中文优先', () => {
        expect(deliveryStatusLine({ objectStatus: 'suspended', objectStatusText: '已挂起', objectStatusFrom: 'reopened', objectStatusFromText: '重新打开' })).toBe('重新打开 → 已挂起');
    });
    it('翻不出中文的原值照抄，不编', () => {
        expect(deliveryStatusLine({ objectStatus: 'in_progress', objectStatusFrom: 'planning' })).toBe('planning → in_progress');
    });
    it('没有变更前只写当前', () => {
        expect(deliveryStatusLine({ objectStatus: 'in_progress', objectStatusText: '进行中' })).toBe('进行中');
    });
    it('什么都没有就空', () => {
        expect(deliveryStatusLine({})).toBe('');
    });
});

describe('formatDeliveryTime', () => {
    it('ISO 转本地可读格式', () => {
        expect(formatDeliveryTime('2026-09-15T13:26:44Z')).toMatch(/^2026-09-15 \d{2}:26:44$/);
    });
    it('坏值原样返回，不留空', () => {
        expect(formatDeliveryTime('not-a-date')).toBe('not-a-date');
        expect(formatDeliveryTime(undefined)).toBe('');
    });
});

describe('deliveryChangeSummary', () => {
    it('取第一条（状态在前），多于一条提示还有几项', () => {
        expect(deliveryChangeSummary({ changeLines: ['状态：重新打开 → 已挂起', '关注人：+钱七'] })).toBe('状态：重新打开 → 已挂起 · 还有 1 项');
        expect(deliveryChangeSummary({ changeLines: ['描述：有修改（+120 字）'] })).toBe('描述：有修改（+120 字）');
    });
    it('老信封没有 change_lines 退回状态行', () => {
        expect(deliveryChangeSummary({ objectStatus: 'in_progress', objectStatusText: '进行中' })).toBe('进行中');
    });
});

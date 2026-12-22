import { describe, expect, it } from 'vitest';
import { briefReason } from './deliveryReasonBrief';

describe('briefReason', () => {
    it('只留人话，丢掉技术原文', () => {
        const full = '地址连不上：对方端口没有服务在监听，确认服务已启动、地址和端口都对（原始信息：Post "http://127.0.0.1:9/dead": dial tcp 127.0.0.1:9: connect: connection refused）';
        expect(briefReason(full)).toBe('地址连不上：对方端口没有服务在监听，确认服务已启动、地址和端口都对');
    });

    it('没有技术原文时原样返回', () => {
        expect(briefReason('对方太忙了')).toBe('对方太忙了');
    });

    it('翻不出人话的技术原文也要显示，只是截短', () => {
        const raw = 'x'.repeat(200);
        const got = briefReason(raw);
        expect(got.startsWith('x')).toBe(true);
        expect(got.length).toBeLessThanOrEqual(61);
        expect(got.endsWith('…')).toBe(true);
    });

    it('空原因不会变成奇怪的省略号', () => {
        expect(briefReason('')).toBe('');
    });
});

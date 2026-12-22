import { describe, expect, it, vi } from 'vitest';
import { buildRealtimeStreamUrl, openRealtimeStream, realtimeObjectKey } from './realtimeClient';

describe('realtimeClient', () => {
    it('对象键与后端频道名的形状一致', () => {
        expect(realtimeObjectKey({ type: 'requirement', id: 'req-1' })).toBe('requirement:req-1');
        expect(realtimeObjectKey({ type: 'work_item', id: 'wi-1' })).toBe('work_item:wi-1');
    });

    it('订阅串按逗号拼接并整体转义', () => {
        const url = buildRealtimeStreamUrl([
            { type: 'requirement', id: 'req-1' },
            { type: 'bug', id: 'bug-1' },
        ]);
        // 逗号必须被转义：不转义的话带特殊字符的 id 会把参数切错。
        expect(url).toBe('/api/realtime/stream?objects=requirement%3Areq-1%2Cbug%3Abug-1');
    });

    it('没有要订阅的对象时不发请求', async () => {
        const { openRealtimeStream } = await import('./realtimeClient');
        let constructed = 0;
        const original = globalThis.EventSource;
        // @ts-expect-error 测试替身
        globalThis.EventSource = class { constructor() { constructed += 1; } close() {} };
        try {
            const stream = openRealtimeStream([], { onSignal: () => undefined });
            stream.close();
            expect(constructed).toBe(0);
        } finally {
            globalThis.EventSource = original;
        }
    });

    // 2026-09-16 生产 P0 善后：服务端把 SSE 关掉后返回 503，EventSource 的 onerror
    // 拿不到状态码，前端此前会每 30 秒无限重试，把控制台刷满红色报错。
    // 下面三条钉死"失败有限次就停手，但不影响探针"。
    describe('连续失败后停止重连', () => {
        const withFakeEventSource = async (
            run: (ctx: { fail: () => void; open: () => void; count: () => number }) => Promise<void> | void,
        ) => {
            const original = globalThis.EventSource;
            const instances: Array<{ onopen?: () => void; onerror?: () => void }> = [];
            // @ts-expect-error 测试替身
            globalThis.EventSource = class {
                onopen?: () => void;
                onerror?: () => void;
                constructor() { instances.push(this); }
                close() {}
            };
            vi.useFakeTimers();
            try {
                await run({
                    fail: () => instances[instances.length - 1]?.onerror?.(),
                    open: () => instances[instances.length - 1]?.onopen?.(),
                    count: () => instances.length,
                });
            } finally {
                vi.useRealTimers();
                globalThis.EventSource = original;
            }
        };

        it('连续失败 3 次之后不再新建连接', async () => {
            await withFakeEventSource(({ fail, count }) => {
                const stream = openRealtimeStream(
                    [{ type: 'requirement', id: 'req-1' }],
                    { onSignal: () => undefined },
                );
                expect(count()).toBe(1);
                fail();                        // 第 1 次失败 → 退避后重连
                vi.advanceTimersByTime(60_000);
                expect(count()).toBe(2);
                fail();                        // 第 2 次失败 → 再重连一次
                vi.advanceTimersByTime(60_000);
                expect(count()).toBe(3);
                fail();                        // 第 3 次失败 → 停手
                vi.advanceTimersByTime(600_000);
                expect(count()).toBe(3);       // 十分钟过去也不再新建
                stream.close();
            });
        });

        it('停手之后仍然通知调用方"没连上"——探针靠这个判据继续跑', async () => {
            await withFakeEventSource(({ fail }) => {
                let disconnected = 0;
                const stream = openRealtimeStream(
                    [{ type: 'requirement', id: 'req-1' }],
                    { onSignal: () => undefined, onDisconnected: () => { disconnected += 1; } },
                );
                for (let i = 0; i < 3; i += 1) {
                    fail();
                    vi.advanceTimersByTime(60_000);
                }
                // 三次失败都要通知到，最后那次（停手的那次）不能吞掉
                expect(disconnected).toBe(3);
                stream.close();
            });
        });

        it('中途连上过就把重试预算还回去', async () => {
            await withFakeEventSource(({ fail, open, count }) => {
                const stream = openRealtimeStream(
                    [{ type: 'requirement', id: 'req-1' }],
                    { onSignal: () => undefined },
                );
                fail();
                vi.advanceTimersByTime(60_000);
                fail();
                vi.advanceTimersByTime(60_000);
                expect(count()).toBe(3);
                open();                        // 连上了 → 预算清零
                fail();                        // 这是新一轮故障的第 1 次
                vi.advanceTimersByTime(60_000);
                expect(count()).toBe(4);       // 没有被上一轮的计数拖累而提前停手
                stream.close();
            });
        });
    });
});

import { normalizeRequirementVersion } from './realtimeClient';

// 探针的返回体是平台信封 { code, message, data }。此前直接把信封当成版本对象，
// work_items 永远 undefined，探针永远发现不了变化（2026-09-10 test 实测）。
describe('normalizeRequirementVersion', () => {
    it('平台信封：从 data 里取字段', () => {
        const v = normalizeRequirementVersion({
            code: 200, message: 'success',
            data: { artifacts: '', work_items: '2026-09-10T13:41:44Z', activity: 'a', schedules: 's', probe_interval_seconds: 30 },
        });
        expect(v.work_items).toBe('2026-09-10T13:41:44Z');
        expect(v.probe_interval_seconds).toBe(30);
    });
    it('扁平对象照样收', () => {
        const v = normalizeRequirementVersion({ work_items: 'x', artifacts: '', activity: '', schedules: '', probe_interval_seconds: 15 });
        expect(v.work_items).toBe('x');
        expect(v.probe_interval_seconds).toBe(15);
    });
    it('形状不对时给默认值，不抛、不产生 undefined', () => {
        const v = normalizeRequirementVersion(null);
        expect(v).toEqual({ artifacts: '', work_items: '', activity: '', schedules: '', probe_interval_seconds: 0, sse_enabled: false });
    });
    // sse_enabled 是"要不要发请求"的闸门（2026-09-16 生产 P0 善后）。
    // 含糊取值一律倒向"不发"：老后端还没下发这个字段时宁可不连，
    // 也不要在网关没放行的环境里重演那次连接饿死。
    it('sse_enabled 只认真正的 true，缺字段/null/字符串一律当关闭', () => {
        expect(normalizeRequirementVersion({ data: { sse_enabled: true } }).sse_enabled).toBe(true);
        expect(normalizeRequirementVersion({ data: {} }).sse_enabled).toBe(false);
        expect(normalizeRequirementVersion({ data: { sse_enabled: null } }).sse_enabled).toBe(false);
        expect(normalizeRequirementVersion({ data: { sse_enabled: 'false' } }).sse_enabled).toBe(false);
        expect(normalizeRequirementVersion({ data: { sse_enabled: 'true' } }).sse_enabled).toBe(false);
        expect(normalizeRequirementVersion({ data: { sse_enabled: 1 } }).sse_enabled).toBe(false);
    });

    it('两轮信封之间的 work_items 差异必须能被比较出来', () => {
        const a = normalizeRequirementVersion({ code: 200, data: { work_items: 'v1' } });
        const b = normalizeRequirementVersion({ code: 200, data: { work_items: 'v2' } });
        expect(a.work_items !== b.work_items).toBe(true);
    });
});

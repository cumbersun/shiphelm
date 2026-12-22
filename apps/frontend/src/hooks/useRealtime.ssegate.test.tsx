/**
 * SSE 由服务端开关驱动（2026-09-16 生产 P0 善后）。
 *
 * 背景：`/api/realtime/` 被外层网关的响应缓冲扣住，连接卡在"既不成功也不失败"，
 * 长期占着每用户连接名额和浏览器的每域名连接数，最后把同域名下的正常接口一起饿死
 * （现象：开到第 6 个需求页签就"加载用户信息失败"，连重新登录都发不出去）。
 *
 * 前端用的是原生 EventSource，onerror 拿不到 HTTP 状态码，自己分不清
 * "服务端关了"和"网络抖了一下"，所以这件事只能由服务端告知：探针返回体里的
 * sse_enabled，取值就是 Nacos 的 Realtime.SSE.Enabled，前端不另设开关。
 *
 * 这里钉死三件事：
 *   1. 服务端没说"可以"之前，一条 EventSource 都不建；
 *   2. 服务端说"可以"之后，自动建连接——不需要重新发前端；
 *   3. 关闭期间探针照常跑。第 3 条是敢关 SSE 的前提：页面的实时感知靠它兜底。
 */
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createElement, type ReactNode } from 'react';
import { useRealtime } from './useRealtime';

const REQ = '904a2caf-6acf-4da2-97e7-194e48f0f5e9';

const versionPayload = (sseEnabled: boolean) => ({
    data: {
        code: 200,
        message: 'success',
        data: {
            artifacts: '', work_items: '', activity: '', schedules: '',
            probe_interval_seconds: 30,
            sse_enabled: sseEnabled,
        },
    },
});

const getMock = vi.fn();
vi.mock('@/utils/request', () => ({ request: { get: (...a: unknown[]) => getMock(...a) } }));

function wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client: new QueryClient() }, children);
}

describe('SSE 由服务端开关驱动', () => {
    let constructed = 0;
    let original: typeof globalThis.EventSource;

    beforeEach(() => {
        constructed = 0;
        getMock.mockReset();
        original = globalThis.EventSource;
        // @ts-expect-error 测试替身
        globalThis.EventSource = class {
            constructor() { constructed += 1; }
            close() {}
        };
    });
    afterEach(() => { globalThis.EventSource = original; });

    it('服务端说 sse_enabled=false 时，一条连接都不建', async () => {
        getMock.mockResolvedValue(versionPayload(false));
        renderHook(() => useRealtime([{ type: 'requirement', id: REQ }], { probeRequirementId: REQ }), { wrapper });
        // 等探针至少回过一轮，确认"问过了、答案是不许"，而不是"还没来得及问"
        await waitFor(() => expect(getMock).toHaveBeenCalled());
        await new Promise((r) => setTimeout(r, 50));
        expect(constructed).toBe(0);
    });

    it('关闭期间探针照常跑——实时感知靠它兜底', async () => {
        getMock.mockResolvedValue(versionPayload(false));
        renderHook(() => useRealtime([{ type: 'requirement', id: REQ }], { probeRequirementId: REQ }), { wrapper });
        await waitFor(() => {
            expect(getMock).toHaveBeenCalledWith(
                `/api/requirements/${REQ}/version`,
                expect.objectContaining({ skipErrorToast: true }),
            );
        });
    });

    it('服务端改口说 sse_enabled=true 时自动建连接，不必重新发前端', async () => {
        getMock.mockResolvedValue(versionPayload(true));
        renderHook(() => useRealtime([{ type: 'requirement', id: REQ }], { probeRequirementId: REQ }), { wrapper });
        await waitFor(() => expect(constructed).toBe(1));
    });
});

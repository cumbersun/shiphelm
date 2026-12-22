import { act, fireEvent, render, screen } from '@testing-library/react';
import type { PropsWithChildren } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { showNotification } from '@gate/gate-ui';
import { copyText } from '@/utils/clipboard';
import { DetailNumberCopy } from './DetailNumberCopy';

vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }));
vi.mock('@gate/gate-ui', () => ({
    showNotification: vi.fn(),
    Tooltip: ({ children }: PropsWithChildren) => children,
}));

const badge = (value = 'REQ-42') => <DetailNumberCopy value={value} label="需求编号" />;
const clickCopy = async () => {
    await act(async () => { fireEvent.click(screen.getByRole('button')); });
};

describe('详情顶部编号复制', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.clearAllMocks();
        vi.mocked(copyText).mockResolvedValue(true);
    });
    afterEach(() => { vi.useRealTimers(); });

    it.each(['REQ-42', 'BUG-858'])('复制 %s 后原位反馈，2 秒恢复且没有成功弹窗', async (value) => {
        render(badge(value));
        await clickCopy();
        expect(copyText).toHaveBeenCalledWith(value);
        expect(screen.getByText('复制成功').getAttribute('aria-hidden')).toBe('false');
        expect(showNotification).not.toHaveBeenCalled();
        act(() => { vi.advanceTimersByTime(2000); });
        expect(screen.getByText(value).getAttribute('aria-hidden')).toBe('false');
        expect(screen.getByText('复制成功').getAttribute('aria-hidden')).toBe('true');
    });

    it('复制失败保留编号并提示失败', async () => {
        vi.mocked(copyText).mockResolvedValue(false);
        render(badge());
        await clickCopy();
        expect(screen.getByText('REQ-42').getAttribute('aria-hidden')).toBe('false');
        expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '复制失败' });
    });

    it('成功期间允许再次复制，并重新计算恢复时间', async () => {
        render(badge());
        await clickCopy();
        act(() => { vi.advanceTimersByTime(1500); });
        await clickCopy();
        act(() => { vi.advanceTimersByTime(500); });
        expect(screen.getByText('复制成功').getAttribute('aria-hidden')).toBe('false');
        act(() => { vi.advanceTimersByTime(1500); });
        expect(screen.getByText('REQ-42').getAttribute('aria-hidden')).toBe('false');
        expect(copyText).toHaveBeenCalledTimes(2);
    });

    it('切换编号后忽略旧复制结果', async () => {
        let resolveCopy!: (ok: boolean) => void;
        vi.mocked(copyText).mockReturnValue(new Promise((resolve) => { resolveCopy = resolve; }));
        const { rerender } = render(badge());
        await clickCopy();
        rerender(badge('REQ-43'));
        await act(async () => { resolveCopy(true); });
        expect(screen.getByText('REQ-43').getAttribute('aria-hidden')).toBe('false');
        expect(screen.getByText('复制成功').getAttribute('aria-hidden')).toBe('true');
    });

    it('关闭详情后忽略尚未返回的失败结果', async () => {
        let resolveCopy!: (ok: boolean) => void;
        vi.mocked(copyText).mockReturnValue(new Promise((resolve) => { resolveCopy = resolve; }));
        const { unmount } = render(badge());
        await clickCopy();
        unmount();
        await act(async () => { resolveCopy(false); });
        expect(showNotification).not.toHaveBeenCalled();
    });
});

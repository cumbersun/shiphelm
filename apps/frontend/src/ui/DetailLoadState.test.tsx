import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { DetailLoadState } from './DetailLoadState';

it.each(['需求', '项目'])('%s keeps close and fullscreen usable while loading, then offers retry on failure', entity => {
    const close = vi.fn(); const retry = vi.fn(); const expand = vi.fn();
    const props = { entity, onClose: close, onRetry: retry, onToggleFullscreen: expand };
    const { rerender } = render(<DetailLoadState {...props} loading />);
    expect(screen.getByRole('status', { name: `正在加载${entity}详情` })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: `关闭${entity}详情` }));
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(close).toHaveBeenCalledOnce(); expect(expand).toHaveBeenCalledOnce();
    rerender(<DetailLoadState {...props} error={{ response: { status: 500 } }} />);
    expect(screen.getByText(`${entity}详情加载失败，请重试`)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(retry).toHaveBeenCalledOnce();
    rerender(<DetailLoadState {...props} retrying error={{ response: { status: 500 } }} />);
    expect(screen.getByRole('button', { name: '重试中…' }).hasAttribute('disabled')).toBe(true);
});

it.each([403, 404])('distinguishes HTTP %s from a temporary failure', status => {
    render(<DetailLoadState entity="需求" error={{ response: { status } }} onClose={vi.fn()} onRetry={vi.fn()} />);
    expect(screen.getByText(status === 403 ? '没有权限查看该需求' : '需求不存在或已删除')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

it.each([403, 404])('recognizes normalized request error status %s', status => {
    render(<DetailLoadState entity="需求" error={{ status }} onClose={vi.fn()} onRetry={vi.fn()} />);
    expect(screen.getByText(status === 403 ? '没有权限查看该需求' : '需求不存在或已删除')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

it.each([
    { status: 200, httpStatus: 200, apiCode: 'PERMISSION_DENIED' },
    { response: { status: 200, data: { code: 'PERMISSION_DENIED' } } },
    { response: { status: 200, data: { errorCode: 'PERMISSION_DENIED' } } },
])('recognizes a business permission error without changing the default label: %j', error => {
    render(<DetailLoadState entity="需求" error={error} onClose={vi.fn()} onRetry={vi.fn()} />);
    expect(screen.getByText('没有权限查看该需求')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

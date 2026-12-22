import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { SendStatus } from './SendStatus';
import { MessageResources } from './MessageResources';
afterEach(() => { cleanup(); vi.useRealTimers(); });
test('slow sends explain waiting, receipt checks cannot be retried in parallel', () => {
    vi.useFakeTimers();
    const message = { id: 'p', role: 'user', content: 'hello', delivery: 'sending' as const, deliveryStartedAt: Date.now() };
    const retry = vi.fn();
    const view = render(<SendStatus message={message} retry={retry} />);
    expect(screen.getByText('正在发送')).toBeTruthy();
    act(() => { vi.advanceTimersByTime(5000); });
    expect(screen.getByText('提交耗时较长，请稍候')).toBeTruthy();
    view.rerender(<SendStatus message={{ ...message, delivery: 'checking' }} retry={retry} />);
    expect(screen.queryByRole('button')).toBeNull();
    view.rerender(<SendStatus message={{ ...message, delivery: 'unknown' }} retry={retry} />);
    fireEvent.click(screen.getByRole('button', { name: '确认并重试' }));
    expect(retry).toHaveBeenCalledTimes(1);
});
test('sent references use the shared chips without edit or removal controls', () => {
    const { container } = render(<MessageResources meta={{ agent: { name: '审查 Agent' }, skills: [{ id: 's', name: '检索' }], materials: [{ id: 'd', name: '需求说明.md', version: 'v2' }] }} />);
    expect(container.querySelectorAll('.cli-resource-chip')).toHaveLength(3);
    expect(container.querySelectorAll('.cli-resource-chip-main > svg')).toHaveLength(3);
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.getByText('需求说明.md').closest('[title]')?.getAttribute('title')).toContain('v2');
});
test('generic external links keep the shared link icon without being labelled as Lark', () => {
    const { container } = render(<MessageResources meta={{ materials: [{ id: 'link', name: '参考事项', kind: 'LINK', linkLabel: '链接' }] }} />);
    expect(screen.getByText('链接')).toBeTruthy();
    expect(screen.queryByText('Lark 链接')).toBeNull();
    expect(container.querySelector('[data-document-icon="link"]')).toBeTruthy();
});

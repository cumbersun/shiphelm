import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { createPortal } from 'react-dom';
import { BugDetailSurface, BugDetailState, BugPropertiesToggle } from './BugDetailSurface';

it('keeps a working close action during loading', () => {
    const close = vi.fn();
    render(<BugDetailState loading onClose={close} onRetry={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '关闭 BUG 详情' }));
    expect(close).toHaveBeenCalledOnce();
    expect(screen.getByRole('status', { name: '正在加载 BUG 详情' })).toBeTruthy();
});

it('offers retry on failure and disables it while refetching', () => {
    const retry = vi.fn();
    const props = { onClose: vi.fn(), onRetry: retry };
    const { rerender } = render(<BugDetailState {...props} />);
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(retry).toHaveBeenCalledOnce();
    rerender(<BugDetailState {...props} retrying />);
    expect(screen.getByRole('button', { name: '重试中…' }).hasAttribute('disabled')).toBe(true);
    rerender(<BugDetailState {...props} notFound />);
    expect(screen.getByText('BUG 不存在或已删除')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

it('Escape closes properties first and returns focus without dismissing the drawer', () => {
    const escape = vi.fn();
    render(<div onKeyDown={escape}><BugDetailSurface header={<BugPropertiesToggle />}>
        <button>property editor</button>
    </BugDetailSurface></div>);
    const toggle = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.keyDown(screen.getByText('property editor'), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(toggle);
    expect(escape).not.toHaveBeenCalled();
});

it('does not consume Escape handled by an editor or a nested portal', () => {
    render(<BugDetailSurface header={<BugPropertiesToggle />}>
        <input aria-label="editor" onKeyDown={e => e.preventDefault()} />
        {createPortal(<button>nested dialog</button>, document.body)}
    </BugDetailSurface>);
    const toggle = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(toggle);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.keyDown(screen.getByText('nested dialog'), { key: 'Escape' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
});

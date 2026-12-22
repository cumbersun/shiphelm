import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DetailDescriptionPreview } from './DetailDescriptionPreview';

afterEach(() => vi.restoreAllMocks());
function height(value: number) {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ height: value, top: 0 } as DOMRect);
}
it('短内容不折叠，长内容默认折叠，展开按钮不触发编辑', () => {
    height(100);
    const edit = vi.fn();
    const view = render(<DetailDescriptionPreview resetKey="a" onClick={edit}>短描述</DetailDescriptionPreview>);
    expect(screen.queryByRole('button')).toBeNull();
    height(600);
    view.rerender(<DetailDescriptionPreview resetKey="a" onClick={edit}>长描述</DetailDescriptionPreview>);
    expect(screen.getByRole('button', { name: '展开全部' }).getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: '展开全部' }));
    expect(screen.getByRole('button', { name: '收起' }).getAttribute('aria-expanded')).toBe('true');
    expect(edit).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '收起' }));
    expect(screen.getByRole('button', { name: '展开全部' })).toBeTruthy();
});
it('切换实体重置折叠，键盘聚焦正文链接时自动展开', () => {
    height(600);
    const view = render(<DetailDescriptionPreview resetKey="a"><a href="#content">正文链接</a></DetailDescriptionPreview>);
    act(() => screen.getByRole('link').focus());
    expect(screen.getByRole('button', { name: '收起' })).toBeTruthy();
    view.rerender(<DetailDescriptionPreview resetKey="b"><a href="#content">正文链接</a></DetailDescriptionPreview>);
    expect(screen.getByRole('button', { name: '展开全部' })).toBeTruthy();
});
it('异步内容尺寸变化重新测量，退出折叠不会丢失正文', () => {
    let resize!: ResizeObserverCallback;
    vi.stubGlobal('ResizeObserver', class { constructor(cb: ResizeObserverCallback) { resize = cb; } observe() {} disconnect() {} });
    height(100);
    render(<DetailDescriptionPreview resetKey="a">图片与正文</DetailDescriptionPreview>);
    height(600);
    act(() => resize([], {} as ResizeObserver));
    expect(screen.getByRole('button', { name: '展开全部' })).toBeTruthy();
    height(100);
    act(() => resize([], {} as ResizeObserver));
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.getByText('图片与正文')).toBeTruthy();
    vi.unstubAllGlobals();
});
it('显式禁用折叠的复用字段保持完整', () => {
    height(600);
    render(<DetailDescriptionPreview resetKey="a" foldable={false}>复盘内容</DetailDescriptionPreview>);
    expect(screen.queryByRole('button')).toBeNull();
});

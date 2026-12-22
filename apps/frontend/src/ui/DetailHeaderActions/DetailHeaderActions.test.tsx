import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { DetailHeaderActions } from './index';

describe('详情通用操作区', () => {
    it('复制、切换全屏和关闭分别调用页面回调，取消全屏跟随外部状态', () => {
        const copy = vi.fn(); const toggle = vi.fn(); const close = vi.fn();
        const { rerender } = render(<DetailHeaderActions copy={{ onClick: copy }} fullscreen={{ expanded: false, onToggle: toggle }} close={{ label: '关闭', onClick: close }} />);
        fireEvent.click(screen.getByRole('button', { name: '复制链接' }));
        expect(copy).toHaveBeenCalledOnce();
        expect(toggle).not.toHaveBeenCalled();
        expect(close).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '全屏' }));
        expect(toggle).toHaveBeenCalledOnce();
        rerender(<DetailHeaderActions fullscreen={{ expanded: true, onToggle: toggle }} close={{ label: '关闭', onClick: close }} />);
        fireEvent.click(screen.getByRole('button', { name: '取消全屏' }));
        expect(toggle).toHaveBeenCalledTimes(2);
        fireEvent.click(screen.getByRole('button', { name: '关闭' }));
        expect(close).toHaveBeenCalledOnce();
    });

    it('空菜单或不传菜单时不显示更多，不保留空组或多余分隔线', () => {
        const { container, rerender } = render(<DetailHeaderActions more={{ items: [] }} close={{ label: '返回', onClick: vi.fn() }} />);
        expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
        expect(container.querySelector('.detail-header-actions-group')).toBeNull();
        rerender(<DetailHeaderActions copy={{ onClick: vi.fn() }} close={{ label: '返回', onClick: vi.fn() }} />);
        expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
        expect(screen.queryByRole('button', { name: '全屏' })).toBeNull();
        expect(container.querySelectorAll('.detail-header-actions-separator')).toHaveLength(0);
    });

    it('菜单内容由页面替换，保留禁用、打开通知、点击回调及关闭行为', () => {
        const terminate = vi.fn(); const restart = vi.fn(); const opened = vi.fn();
        const close = { label: '关闭', onClick: vi.fn() };
        const { rerender } = render(<DetailHeaderActions more={{ items: [
            { key: 'terminate', label: '终止需求', disabled: true, onClick: terminate },
            { key: 'restart', label: '重启需求', onClick: restart },
        ], onOpenChange: opened }} close={close} />);
        fireEvent.click(screen.getByRole('button', { name: '更多' }));
        expect(opened).toHaveBeenCalledWith(true);
        fireEvent.click(screen.getByRole('button', { name: '终止需求' }));
        expect(terminate).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '重启需求' }));
        expect(restart).toHaveBeenCalledOnce();
        expect(opened).toHaveBeenLastCalledWith(false);
        expect(screen.queryByText('重启需求')).toBeNull();
        rerender(<DetailHeaderActions more={{ items: [{ key: 'delete-project', label: '删除项目' }] }} close={close} />);
        fireEvent.click(screen.getByRole('button', { name: '更多' }));
        expect(screen.getByRole('button', { name: '删除项目' })).toBeTruthy();
        expect(screen.queryByText('重启需求')).toBeNull();
    });

    it('可独立禁用复制与返回，并保留各页面的提示名称', () => {
        const copy = vi.fn(); const close = vi.fn();
        render(<DetailHeaderActions copy={{ label: '复制任务链接', onClick: copy, disabled: true }} close={{ label: '返回需求详情', onClick: close, disabled: true }} />);
        fireEvent.click(screen.getByRole('button', { name: '复制任务链接' }));
        fireEvent.click(screen.getByRole('button', { name: '返回需求详情' }));
        expect(copy).not.toHaveBeenCalled();
        expect(close).not.toHaveBeenCalled();
        expect(screen.queryByText('本地工具')).toBeNull();
    });

    it('调用方节点位于操作组和关闭按钮之间', () => {
        const { container } = render(<DetailHeaderActions
            copy={{ onClick: vi.fn() }}
            beforeClose={<button type="button" aria-label="前往云枢应用管理">云枢</button>}
            close={{ label: '关闭', onClick: vi.fn() }}
        />);
        const labels = [...container.querySelectorAll('button')].map((button) => button.getAttribute('aria-label'));
        expect(labels).toEqual(['复制链接', '前往云枢应用管理', '关闭']);
    });

    it('保留独立任务的更多操作名称及忙碌禁用状态', () => {
        const opened = vi.fn();
        render(<DetailHeaderActions more={{ label: '更多操作', disabled: true, items: [{ key: 'delete', label: '删除任务' }], onOpenChange: opened }} close={{ label: '关闭任务', onClick: vi.fn() }} />);
        const button = screen.getByRole('button', { name: '更多操作' });
        expect(button.hasAttribute('disabled')).toBe(true);
        fireEvent.click(button);
        expect(screen.queryByText('删除任务')).toBeNull();
        expect(opened).not.toHaveBeenCalled();
    });
});


it('窄 Header 将复制、全屏、编号和额外入口收纳；Esc 仅关闭菜单并归还焦点', async () => {
    const measure = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 390, height: 40, top: 0, bottom: 40, left: 0, right: 390, x: 0, y: 0, toJSON() {} });
    const copy = vi.fn(); const number = vi.fn(); const extra = vi.fn(); const close = vi.fn();
    const outside = vi.fn();
    try {
        render(<header data-detail-header="" onKeyDown={outside}><DetailHeaderActions
            copy={{ onClick: copy }} numberCopy={{ label: '复制需求编号', onClick: number }}
            fullscreen={{ expanded: false, onToggle: vi.fn() }}
            beforeClose={<button>外部工具</button>}
            overflowItems={[{ key: 'tool', label: '外部工具', onClick: extra }]}
            close={{ label: '关闭', onClick: close }} /></header>);
        expect(screen.queryByRole('button', { name: '复制链接' })).toBeNull();
        expect(screen.queryByRole('button', { name: '外部工具' })).toBeNull();
        const more = screen.getByRole('button', { name: '更多' });
        fireEvent.click(more);
        fireEvent.click(screen.getByRole('button', { name: '复制需求编号' }));
        expect(number).toHaveBeenCalledOnce();
        expect(copy).not.toHaveBeenCalled();
        fireEvent.click(more);
        expect(screen.getByRole('button', { name: '全屏' })).toBeTruthy();
        fireEvent.keyDown(screen.getByRole('button', { name: '复制链接' }), { key: 'Escape' });
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
        expect(screen.queryByRole('button', { name: '复制链接' })).toBeNull();
        expect(close).not.toHaveBeenCalled();
        expect(document.activeElement).toBe(more);
    } finally { measure.mockRestore(); }
});

it('keeps properties immediately before close, after optional tools', () => {
    render(<DetailHeaderActions beforeClose={<button>云枢</button>} propertiesToggle={<button>隐藏属性</button>} close={{ label: '关闭', onClick: vi.fn() }} />);
    expect(screen.getByRole('button', { name: '隐藏属性' }).nextElementSibling).toBe(screen.getByRole('button', { name: '关闭' }));
    expect(screen.getByRole('button', { name: '云枢' }).nextElementSibling).toBe(screen.getByRole('button', { name: '隐藏属性' }));
});

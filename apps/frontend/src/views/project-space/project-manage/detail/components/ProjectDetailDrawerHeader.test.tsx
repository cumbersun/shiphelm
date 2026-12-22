import { act, fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { showNotification } from '@gate/gate-ui';
import { copyText } from '@/utils/clipboard';
import { ProjectDetailDrawerHeader, type ProjectDetailDrawerHeaderProps } from './ProjectDetailDrawerHeader';

vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }));
vi.mock('@gate/gate-ui', () => ({
    showNotification: vi.fn(),
    Input: ({ styles: _styles, h: _h, size: _size, ...props }: any) => <input {...props} />,
}));
const save = vi.fn();
const outerEscape = vi.fn();
function Header({ editable = true }: { editable?: boolean }) {
    return <div onKeyDown={event => { if (event.key === 'Escape') outerEscape(); }}>
        <ProjectDetailDrawerHeader
            projectForDisplay={{ id: 'p1', name: '项目名称', projectNo: 'PRJ-1' } as ProjectDetailDrawerHeaderProps['projectForDisplay']}
            isPageMode={false} isFullscreen={false} isDetailLoading={false} detailUrl="http://localhost/projects/p1"
            onSaveTitle={save} onSyncFullscreen={vi.fn()} onClose={vi.fn()} canEditProjectFields={editable} />
    </div>;
}
beforeEach(() => { vi.clearAllMocks(); vi.mocked(copyText).mockResolvedValue(true); });
it('Esc discards an edited title without saving or closing its drawer', () => {
    render(<Header />);
    fireEvent.click(screen.getByRole('button', { name: '编辑项目名称' }));
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '不保存的名称' } });
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
    expect(screen.getByRole('button', { name: '编辑项目名称' })).toBeTruthy();
    expect(save).not.toHaveBeenCalled();
    expect(outerEscape).not.toHaveBeenCalled();
});
it('holds the measured title width while typing', () => {
    render(<Header />);
    const title = screen.getByRole('button', { name: '编辑项目名称' });
    vi.spyOn(title, 'getBoundingClientRect').mockReturnValue({ width: 310 } as DOMRect);
    fireEvent.click(title);
    expect(screen.getByRole('textbox').parentElement?.style.width).toBe('310px');
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '更多文字' } });
    expect(screen.getByRole('textbox').parentElement?.style.width).toBe('310px');
});
it('IME Enter does not save; normal Enter still saves the trimmed title once', () => {
    render(<Header />);
    fireEvent.click(screen.getByRole('button', { name: '编辑项目名称' }));
    const input = screen.getByRole('textbox');
    fireEvent.change(input, { target: { value: ' 新名称 ' } });
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true, keyCode: 229 });
    expect(save).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox')).toBe(input);
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(save).toHaveBeenCalledWith('新名称');
    expect(save).toHaveBeenCalledTimes(1);
});
it('read-only title has no editor', () => {
    render(<Header editable={false} />);
    expect(screen.queryByRole('button', { name: '编辑项目名称' })).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
});
it.each([true, false])('link copying reports success or failure (%s)', async ok => {
    vi.mocked(copyText).mockResolvedValue(ok);
    render(<Header />);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '复制链接' })); });
    expect(copyText).toHaveBeenCalledWith('http://localhost/projects/p1');
    expect(showNotification).toHaveBeenCalledWith(ok ? { type: 'success', message: '链接已复制' } : { type: 'error', message: '复制失败' });
});
it('project number copies with the shared inline feedback', async () => {
    render(<Header />);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '复制项目 ID：PRJ-1' })); });
    expect(copyText).toHaveBeenCalledWith('PRJ-1');
    expect(screen.getByText('复制成功').getAttribute('aria-hidden')).toBe('false');
    expect(showNotification).not.toHaveBeenCalled();
});

it('shows the project delete overflow entry only to a system administrator', () => {
    const onDeleteProject = vi.fn();
    const props = {
        projectForDisplay: { id: 'p1', name: '项目名称', projectNo: 'PRJ-1' } as ProjectDetailDrawerHeaderProps['projectForDisplay'],
        isPageMode: false,
        isFullscreen: false,
        isDetailLoading: false,
        detailUrl: 'http://localhost/projects/p1',
        onSaveTitle: vi.fn(),
        onSyncFullscreen: vi.fn(),
        onClose: vi.fn(),
        canEditProjectFields: false,
    };
    const { rerender } = render(<ProjectDetailDrawerHeader {...props} />);
    expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
    rerender(<ProjectDetailDrawerHeader {...props} canDeleteProject onDeleteProject={onDeleteProject} />);
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
    fireEvent.click(screen.getByText('删除项目'));
    expect(onDeleteProject).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(props.onSyncFullscreen).toHaveBeenCalledWith(true);
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(props.onClose).toHaveBeenCalledOnce();
    rerender(<ProjectDetailDrawerHeader {...props} isPageMode />);
    expect(screen.queryByRole('button', { name: '全屏' })).toBeNull();
    expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '返回项目列表' }));
    expect(props.onClose).toHaveBeenCalledTimes(2);
});

import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DetailHeaderTitle } from './DetailHeaderTitle';

afterEach(() => { vi.useRealTimers(); });

it('Esc 丢弃草稿且不因退出触发保存，重新打开显示原值', () => {
    const save = vi.fn();
    render(<DetailHeaderTitle title="原标题" label="需求标题" onSave={save} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑需求标题' }));
    const input = screen.getByRole('textbox');
    fireEvent.change(input, { target: { value: '草稿' } });
    fireEvent.keyDown(input, { key: 'Escape' });
    fireEvent.blur(input);
    expect(save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '编辑需求标题' }));
    expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('原标题');
});
it('失焦保存不抢回焦点，loading 切换成功图标并在两秒后消失', async () => {
    vi.useFakeTimers();
    let finish!: () => void;
    const save = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    render(<><DetailHeaderTitle title="原标题" onSave={save} /><button>其他操作</button></>);
    fireEvent.click(screen.getByRole('button', { name: '编辑标题' }));
    const input = screen.getByRole('textbox');
    fireEvent.change(input, { target: { value: ' 新标题 ' } });
    act(() => screen.getByRole('button', { name: '其他操作' }).focus());
    expect(save).toHaveBeenCalledExactlyOnceWith('新标题');
    expect(screen.getByRole('status', { name: '正在保存标题' }).textContent).toBe('');
    expect(screen.getByRole('textbox').previousElementSibling?.getAttribute('role')).toBe('status');
    await act(async () => { finish(); });
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.getByRole('status', { name: '标题已保存' })).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '其他操作' }));
    act(() => { vi.advanceTimersByTime(2000); });
    expect(screen.queryByRole('status')).toBeNull();
});
it('未修改时失焦退出且不请求、不显示成功图标', async () => {
    const save = vi.fn();
    render(<DetailHeaderTitle title="原标题" onSave={save} />);
    fireEvent.click(screen.getByRole('button'));
    await act(async () => { fireEvent.blur(screen.getByRole('textbox')); });
    expect(save).not.toHaveBeenCalled();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('status')).toBeNull();
});
it('中文输入过程中失焦，等待组合结束后只保存完整内容', async () => {
    const save = vi.fn().mockResolvedValue(undefined);
    render(<DetailHeaderTitle title="原标题" onSave={save} />);
    fireEvent.click(screen.getByRole('button'));
    const input = screen.getByRole('textbox');
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: '中文草稿' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    fireEvent.blur(input);
    expect(save).not.toHaveBeenCalled();
    await act(async () => { fireEvent.compositionEnd(input); });
    expect(save).toHaveBeenCalledExactlyOnceWith('中文草稿');
});
it('保存失败保留草稿；重试成功退出；保存期间防止重复提交', async () => {
    let finish!: () => void;
    const save = vi.fn().mockRejectedValueOnce(new Error('network')).mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve; }));
    render(<DetailHeaderTitle title="原标题" onSave={save} />);
    fireEvent.click(screen.getByRole('button'));
    fireEvent.change(screen.getByRole('textbox'), { target: { value: ' 新标题 ' } });
    await act(async () => { fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' }); });
    expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe(' 新标题 ');
    expect(screen.getByRole('alert')).toBeTruthy();
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    expect(save).toHaveBeenCalledTimes(2);
    expect(save).toHaveBeenLastCalledWith('新标题');
    await act(async () => { finish(); });
    expect(screen.queryByRole('textbox')).toBeNull();
});
it('只读标题可聚焦查看，不能进入编辑', () => {
    render(<DetailHeaderTitle title="只读标题" readOnly onSave={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '只读标题' }));
    expect(screen.queryByRole('textbox')).toBeNull();
});

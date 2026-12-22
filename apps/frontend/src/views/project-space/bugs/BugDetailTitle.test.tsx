import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { BugDetailTitle } from './BugDetailTitle';
import type { InputHTMLAttributes } from 'react';

vi.mock('@gate/gate-ui', () => ({
    showNotification: vi.fn(),
    Input: ({ classNames: _classNames, h: _height, size: _size, ...props }: InputHTMLAttributes<HTMLInputElement> & { classNames?: unknown; h?: number }) => <input {...props} />,
}));

describe('BUG 标题编辑', () => {
    it('Esc 取消修改且不冒泡关闭抽屉', () => {
        const save = vi.fn();
        const keyDown = vi.fn();
        render(<div onKeyDown={keyDown}><BugDetailTitle title="原标题" onSave={save} /></div>);
        fireEvent.click(screen.getByRole('button', { name: '编辑 BUG 标题' }));
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '未保存标题' } });
        fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(screen.getByRole('button').textContent).toBe('原标题');
        expect(save).not.toHaveBeenCalled();
        expect(keyDown).not.toHaveBeenCalled();
    });

    it('Enter 后失焦只提交一次，保存修剪后的标题', async () => {
        let finish!: () => void;
        const save = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
        render(<BugDetailTitle title="原标题" onSave={save} />);
        fireEvent.click(screen.getByRole('button'));
        const input = screen.getByRole('textbox');
        fireEvent.change(input, { target: { value: ' 新标题 ' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        fireEvent.blur(input);
        expect(save).toHaveBeenCalledExactlyOnceWith('新标题');
        await act(async () => { finish(); });
    });

    it('输入法确认候选词不会提交，空标题保留输入并提示', () => {
        const save = vi.fn();
        render(<BugDetailTitle title="原标题" onSave={save} />);
        fireEvent.click(screen.getByRole('button'));
        const input = screen.getByRole('textbox');
        fireEvent.change(input, { target: { value: '候选词' } });
        fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
        expect(save).not.toHaveBeenCalled();
        fireEvent.change(input, { target: { value: '  ' } });
        fireEvent.blur(input);
        expect(save).not.toHaveBeenCalled();
        fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
        expect(screen.getByRole('alert').textContent).toContain('请输入');
        expect(screen.getByRole('textbox')).toBe(input);
    });

    it('保存失败时保留草稿并提示重试', async () => {
        const save = vi.fn().mockRejectedValue(new Error('保存失败'));
        render(<BugDetailTitle title="原标题" onSave={save} />);
        fireEvent.click(screen.getByRole('button'));
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '新标题' } });
        await act(async () => { fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' }); });
        expect(save).toHaveBeenCalledExactlyOnceWith('新标题');
        expect(screen.getByRole('alert').textContent).toContain('保存失败');
        expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('新标题');
    });
});

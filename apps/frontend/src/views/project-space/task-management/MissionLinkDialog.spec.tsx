import { expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MissionLinkDialog } from './MissionLinkDialog';

test('添加链接校验 HTTP(S)，提交期间避免重复请求并禁止取消，成功关闭', async () => {
    let resolve!: () => void;
    const onSubmit = vi.fn(() => new Promise<void>(done => { resolve = done; }));
    const onClose = vi.fn();
    render(<MissionLinkDialog onSubmit={onSubmit} onClose={onClose} />);
    const add = screen.getByRole('button', { name: '添加' }) as HTMLButtonElement;
    expect(add.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('链接名称'), { target: { value: ' 文档 ' } });
    fireEvent.change(screen.getByLabelText('链接地址'), { target: { value: 'javascript:alert(1)' } });
    fireEvent.click(add);
    expect(screen.getByRole('alert').textContent).toContain('HTTP');
    expect(onSubmit).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('链接地址'), { target: { value: 'https://example.com' } });
    fireEvent.keyDown(screen.getByLabelText('链接地址'), { key: 'Enter' });
    fireEvent.click(add);
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(onClose).not.toHaveBeenCalled();
    expect(onSubmit).toHaveBeenCalledExactlyOnceWith('文档', 'https://example.com/');
    resolve();
    await waitFor(() => expect(onClose).toHaveBeenCalledOnce());
});

test('取消直接关闭，不创建文档', () => {
    const onClose = vi.fn();
    const onSubmit = vi.fn();
    render(<MissionLinkDialog onSubmit={onSubmit} onClose={onClose} />);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(onClose).toHaveBeenCalledOnce();
    expect(onSubmit).not.toHaveBeenCalled();
});

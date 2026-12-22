import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ArtifactPreviewModal } from '@/components/ArtifactPreviewModal';

vi.mock('@/components/ArtifactPreviewBody', () => ({ ArtifactPreviewBody: ({ body }: { body: string }) => <p>{body}</p> }));
vi.mock('framer-motion', () => ({ useReducedMotion: () => false }));

it('shows the file title during loading, then reveals content in the same dialog', () => {
    const close = vi.fn();
    const { rerender } = render(<ArtifactPreviewModal open fileName="notes.txt" body="" loading onClose={close} />);
    expect(screen.getByText('notes.txt')).toBeTruthy();
    expect(screen.getByText('加载文件内容...')).toBeTruthy();
    const dialog = screen.getByRole('dialog');
    rerender(<ArtifactPreviewModal open fileName="notes.txt" body="Loaded document" onClose={close} />);
    expect(screen.getByRole('dialog')).toBe(dialog);
    expect(screen.getByText('Loaded document')).toBeTruthy();
    expect(screen.queryByText('加载文件内容...')).toBeNull();
});

it('the new close button still asks before discarding unsaved edits', () => {
    const close = vi.fn();
    render(<ArtifactPreviewModal open fileName="notes.txt" body="Original" canEditContent onSave={vi.fn()} onClose={close} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑文档' }));
    fireEvent.change(screen.getByRole('textbox', { name: '正文源码编辑' }), { target: { value: 'Changed' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    expect(screen.getByText('放弃未保存修改？')).toBeTruthy();
    expect(close).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '继续编辑' }));
    expect((screen.getByRole('textbox', { name: '正文源码编辑' }) as HTMLTextAreaElement).value).toBe('Changed');
    expect(screen.queryByText('放弃未保存修改？')).toBeNull();
});

it('disables the close button while saving', () => {
    render(<ArtifactPreviewModal open fileName="notes.txt" body="Original" saving onClose={vi.fn()} />);
    expect((screen.getByRole('button', { name: '关闭预览' }) as HTMLButtonElement).disabled).toBe(true);
});

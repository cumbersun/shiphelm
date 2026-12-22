import { File } from 'node:buffer';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode, InputHTMLAttributes } from 'react';
import { beforeEach, expect, it, vi } from 'vitest';
import { UploadSkillModal } from './UploadSkillModal';

const mocks = vi.hoisted(() => ({ analyze: vi.fn(), notify: vi.fn() }));
vi.mock('@/api/spaceSkillApi', () => ({ analyzeGlobalSkillContent: mocks.analyze }));
vi.mock('@/ui', () => {
    const Container = ({ children }: { children?: ReactNode }) => <div>{children}</div>;
    const Dialog = Object.assign(Container, { Content: Container, Header: Container, Body: Container, Footer: Container });
    return { Dialog };
});
vi.mock('@gate/gate-ui', () => ({
    Tooltip: ({ children }: { children?: ReactNode }) => <>{children}</>,
    Avatar: () => null,
    Button: ({ children, disabled, onClick }: { children?: ReactNode; disabled?: boolean; onClick?: () => void }) => <button disabled={disabled} onClick={onClick}>{children}</button>,
    Input: ({ type: _type, size: _size, classNames: _classNames, ...props }: Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> & { size?: string; classNames?: unknown }) => <input {...props} />,
    Select: () => null,
    Textarea: () => null,
    showNotification: mocks.notify,
}));
beforeEach(() => {
    mocks.notify.mockReset();
    mocks.analyze.mockReset().mockResolvedValue({ overview: {} });
});

it('shows a format hint, blocks next and does not call AI for a nonstandard Skill', async () => {
    const onCreate = vi.fn();
    const { container } = render(<UploadSkillModal open onCancel={vi.fn()} onCreate={onCreate} />);
    fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files: [new File(['# Ordinary Markdown'], 'SKILL.md')] } });
    await waitFor(() => expect(mocks.notify).toHaveBeenCalledWith({ type: 'error', message: expect.stringMatching(/不是标准的 SKILL.md.*元信息/) }));
    expect((screen.getByRole('button', { name: '下一步' }) as HTMLButtonElement).disabled).toBe(true);
    expect(mocks.analyze).not.toHaveBeenCalled();
    expect(onCreate).not.toHaveBeenCalled();
});

it('clears a previously valid selection when its replacement is invalid', async () => {
    const { container } = render(<UploadSkillModal open onCancel={vi.fn()} onCreate={vi.fn()} />);
    const input = container.querySelector('input[type="file"]')!;
    fireEvent.change(input, { target: { files: [new File(['---\nname: review\ndescription: Review requirements\n---\n# Instructions'], 'SKILL.md')] } });
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledTimes(1));
    expect((screen.getByRole('button', { name: '下一步' }) as HTMLButtonElement).disabled).toBe(false);
    fireEvent.change(input, { target: { files: [new File(['# Invalid replacement'], 'SKILL.md')] } });
    await waitFor(() => expect(mocks.notify).toHaveBeenCalled());
    expect((screen.getByRole('button', { name: '下一步' }) as HTMLButtonElement).disabled).toBe(true);
    expect(mocks.analyze).toHaveBeenCalledTimes(1);
});


it('edits the version and carries it through preview and publishing', async () => {
    const onCreate = vi.fn().mockResolvedValue(undefined);
    const { container } = render(<UploadSkillModal open onCancel={vi.fn()} onCreate={onCreate} />);
    fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files: [new File(['---\nname: review\ndescription: Review requirements\n---\n# Instructions'], 'SKILL.md')] } });
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    const version = screen.getByDisplayValue('v1.0') as HTMLInputElement;
    expect(version.readOnly).toBe(false);
    fireEvent.change(version, { target: { value: '   ' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(mocks.notify).toHaveBeenCalledWith({ type: 'warning', message: '请输入版本号' });
    fireEvent.change(version, { target: { value: 'invalid' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(mocks.notify).toHaveBeenCalledWith({ type: 'warning', message: expect.stringContaining('版本号格式') });
    fireEvent.change(version, { target: { value: ' v2.3 ' } });
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.click(screen.getByRole('button', { name: '上一步' }));
    expect((screen.getByRole('textbox', { name: '版本号' }) as HTMLInputElement).value).toBe(' v2.3 ');
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    expect(screen.getByText('v2.3')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '发布' }));
    await waitFor(() => expect(onCreate).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ version: 'v2.3' })));
});


it('shows unified AI failure copy and allows retry', async () => {
    mocks.analyze.mockRejectedValueOnce(new Error('Request failed with status code 504'));
    const { container } = render(<UploadSkillModal open onCancel={vi.fn()} onCreate={vi.fn()} />);
    fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files: [new File(['---\nname: review\ndescription: Review requirements\n---\n# Instructions'], 'SKILL.md')] } });
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    fireEvent.click(screen.getByRole('button', { name: '下一步' }));
    await waitFor(() => expect(screen.getByText('AI执行失败，请重试。')).toBeTruthy());
    expect(screen.queryByText(/Request failed/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText('AI执行失败，请重试。')).toBeNull());
});

it('shows a removable attachment after parsing and clears it on removal', async () => {
    const { container } = render(<UploadSkillModal open onCancel={vi.fn()} onCreate={vi.fn()} />);
    fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files: [new File(['---\nname: review\ndescription: Review requirements\n---\n# Instructions'], 'SKILL.md')] } });
    await waitFor(() => expect(mocks.analyze).toHaveBeenCalledTimes(1));
    expect(screen.getByText('点击上传 SKILL.md 或 Skill 压缩包')).toBeTruthy();
    expect(screen.getByText('SKILL.md')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '移除 SKILL.md' }));
    expect(screen.queryByText('SKILL.md')).toBeNull();
    expect((screen.getByRole('button', { name: '下一步' }) as HTMLButtonElement).disabled).toBe(true);
});

it('keeps an invalid attachment visible with an error and allows removing it', async () => {
    const { container } = render(<UploadSkillModal open onCancel={vi.fn()} onCreate={vi.fn()} />);
    fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files: [new File(['invalid'], 'broken.md')] } });
    await waitFor(() => expect(mocks.notify).toHaveBeenCalled());
    expect(screen.getByRole('listitem').getAttribute('aria-invalid')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '移除 broken.md' }));
    expect(screen.queryByRole('listitem')).toBeNull();
});

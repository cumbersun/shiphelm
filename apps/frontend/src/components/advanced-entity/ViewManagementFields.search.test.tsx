import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import { ViewManagementFields } from './ViewManagementFields';

vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');

beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});

function Field({ onChange }: { onChange: ReturnType<typeof vi.fn> }) {
    const [value, setValue] = useState({ ...defaultViewSettings(), folderId: 'root' });
    return <ThemeProvider><ViewManagementFields value={value} folders={[
        { value: 'root', label: '平台' },
        { value: 'child', label: '平台 / 回归' },
        { value: 'other', label: '设计' },
    ]} disabled={false} editing={false} onChange={next => { setValue(next); onChange(next); }} /></ThemeProvider>;
}

it('searches folder paths and selects a matching child without changing the selection while typing', async () => {
    const onChange = vi.fn();
    render(<Field onChange={onChange} />);
    fireEvent.click(screen.getByRole('textbox', { name: '所属文件夹' }));
    await screen.findByRole('option', { name: '平台' });
    const search = screen.getAllByPlaceholderText('搜索文件夹名称或路径')[0];
    fireEvent.change(search, { target: { value: '平台' } });
    expect(await screen.findByRole('option', { name: '平台' })).toBeTruthy();
    expect(screen.getByRole('option', { name: '平台 / 回归' })).toBeTruthy();
    expect(screen.queryByRole('option', { name: '设计' })).toBeNull();
    fireEvent.change(search, { target: { value: '回归' } });
    expect(screen.queryByRole('option', { name: '平台' })).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('option', { name: '平台 / 回归' }));
    await waitFor(() => expect(onChange).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ folderId: 'child' })));
});

it('shows a no-match state and restores all options when the search is cleared', async () => {
    render(<Field onChange={vi.fn()} />);
    fireEvent.click(screen.getByRole('textbox', { name: '所属文件夹' }));
    await screen.findByRole('option', { name: '平台' });
    const search = screen.getAllByPlaceholderText('搜索文件夹名称或路径')[0];
    fireEvent.change(search, { target: { value: '不存在' } });
    expect(await screen.findByText('暂无匹配的文件夹')).toBeTruthy();
    expect(screen.queryAllByRole('option')).toHaveLength(0);
    fireEvent.change(search, { target: { value: '' } });
    await waitFor(() => expect(screen.getAllByRole('option')).toHaveLength(3));
    expect((screen.getByRole('textbox', { name: '所属文件夹' }) as HTMLInputElement).value).toBe('平台');
});

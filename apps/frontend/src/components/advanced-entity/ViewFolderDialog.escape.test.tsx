import { ThemeProvider } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import { ViewFolderDialog } from './ViewFolderDialog';
import type { ViewManagementCatalog } from '@/api/queryViewManagementApi';
vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');
beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});
const catalog = { businesses: [{ id: 'b1', name: '业务一' }], folders: [], canCreateRoot: true } as unknown as ViewManagementCatalog;
it('business cascader Escape closes only the menu and retains the folder form', async () => {
    const close = vi.fn(); const save = vi.fn(); const user = userEvent.setup();
    render(<ThemeProvider><ViewFolderDialog catalog={catalog} submitting={false} onClose={close} onCreate={save} /></ThemeProvider>);
    await act(async () => { await new Promise(requestAnimationFrame); });
    await user.click(screen.getByLabelText('业务线', { exact: true }));
    await screen.findByPlaceholderText('搜索业务线');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull());
    expect(close).not.toHaveBeenCalled(); expect(save).not.toHaveBeenCalled();
    expect(screen.getByText('新建空间文件夹')).toBeTruthy();
});
it('scope Escape preserves the entered personal-folder name without saving', async () => {
    const close = vi.fn(); const save = vi.fn(); const user = userEvent.setup();
    render(<ThemeProvider><ViewFolderDialog scope="personal" catalog={catalog} submitting={false} onClose={close} onCreate={save} /></ThemeProvider>);
    await act(async () => { await new Promise(requestAnimationFrame); });
    fireEvent.change(screen.getByLabelText('文件夹名称', { exact: true }), { target: { value: '保留名称' } });
    await user.click(screen.getByLabelText('文件夹归属', { exact: true }));
    await user.keyboard('{Escape}');
    expect(close).not.toHaveBeenCalled(); expect(save).not.toHaveBeenCalled();
    expect(screen.getByLabelText('文件夹名称', { exact: true })).toHaveProperty('value', '保留名称');
});

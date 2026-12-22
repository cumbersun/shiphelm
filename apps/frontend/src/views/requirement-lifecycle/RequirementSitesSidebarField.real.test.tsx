import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { RequirementSitesSidebarField } from './RequirementSitesSidebarField';

// These regressions need the actual Gate menu: its disabled prop alone does not block option callbacks.
vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');

beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});

function deferred() {
    let resolve!: () => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<void>((accept, decline) => { resolve = accept; reject = decline; });
    return { promise, resolve, reject };
}

it('分站详情提示待填并提供分站全局，保存后保留最后一项', async () => {
    const save = vi.fn();
    function RegionalField() {
        const [sites, setSites] = useState<string[]>([]);
        return <RequirementSitesSidebarField regional required value={sites} onSave={value => {
            save(value);
            setSites(value);
        }} />;
    }
    render(<ThemeProvider><RegionalField /></ThemeProvider>);
    expect(screen.getByText('待填（必填）')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    expect(screen.queryByRole('option', { name: '不涉及' })).toBeNull();
    fireEvent.click(await screen.findByRole('option', { name: '分站全局' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(save).toHaveBeenCalledExactlyOnceWith(['REGIONAL_GLOBAL']));
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    fireEvent.click(await screen.findByRole('option', { name: '分站全局' }));
    expect(screen.getByRole('alert').textContent).toContain('至少保留 1 个站点');
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    expect(save).toHaveBeenCalledTimes(1);
    expect(screen.queryByText('待填（必填）')).toBeNull();
});

function Field({ onSave, controlledSaving }: { onSave: (next: string[]) => Promise<void>; controlledSaving: boolean }) {
    const [sites, setSites] = useState(['MAIN']);
    const [saving, setSaving] = useState(false);
    return <RequirementSitesSidebarField value={sites} saving={controlledSaving && saving} onSave={async (next) => {
        setSaving(true);
        try { await onSave(next); setSites(next); } finally { setSaving(false); }
    }} />;
}

it.each([true, false])('closes immediately and blocks duplicate saves while pending (external saving=%s)', async (controlledSaving) => {
    const pending = deferred();
    const onSave = vi.fn(() => pending.promise);
    const closeDetail = vi.fn();
    render(<ThemeProvider><div onKeyDown={closeDetail}><Field onSave={onSave} controlledSaving={controlledSaving} /></div></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    fireEvent.click(await screen.findByRole('option', { name: 'AU' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['MAIN', 'AU']));
    expect((screen.getByRole('button', { name: '编辑所属站点' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(closeDetail).not.toHaveBeenCalled();
    await act(async () => { pending.resolve(); await pending.promise; });
    expect(screen.queryByRole('option', { name: 'TR' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    expect(screen.getByRole('option', { name: 'AU' }).getAttribute('aria-selected')).toBe('true');
});

it('retains the submitted draft after failure and permits selecting and retrying once the save settles', async () => {
    const pending = deferred();
    const onSave = vi.fn().mockImplementationOnce(() => pending.promise).mockResolvedValueOnce(undefined);
    render(<ThemeProvider><Field onSave={onSave} controlledSaving={false} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    fireEvent.click(await screen.findByRole('option', { name: 'AU' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['MAIN', 'AU']));
    expect(screen.queryByRole('listbox')).toBeNull();
    await act(async () => { pending.reject(new Error('save failed')); await pending.promise.catch(() => undefined); });
    expect(screen.getByRole('alert').textContent).toBe('保存失败，请重试');
    expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toContain('AU');
    expect(screen.getByRole('button', { name: '编辑所属站点' }).textContent).not.toContain('TR');
    expect(screen.queryByRole('listbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    fireEvent.click(await screen.findByRole('option', { name: 'TR' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(2));
    expect(onSave.mock.calls[1][0]).toEqual(['MAIN', 'AU', 'TR']);
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    expect(screen.getByRole('option', { name: 'TR' }).getAttribute('aria-selected')).toBe('true');
});

it('真实站点菜单保留最后一项，允许添加后替换', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ThemeProvider><Field onSave={onSave} controlledSaving={false} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属站点' }));
    fireEvent.click(await screen.findByRole('option', { name: '主站' }));
    expect(screen.getByRole('button', { name: '编辑所属站点' }).textContent).toContain('主站');
    fireEvent.click(screen.getByRole('option', { name: '不涉及' }));
    fireEvent.click(screen.getByRole('option', { name: '不涉及' }));
    expect(screen.getByRole('button', { name: '编辑所属站点' }).textContent).toContain('不涉及');
    fireEvent.click(screen.getByRole('option', { name: 'AU' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['AU']));
});

it('浮层删除立即保存、拦截重复提交，失败可重试且保留最后一项', async () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1);
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 40 } as DOMRect);
    const pending = deferred();
    const save = vi.fn().mockImplementationOnce(() => pending.promise).mockResolvedValue(undefined);
    function Preview() {
        const [value, setValue] = useState(['MAIN', 'AU', 'TR']);
        return <RequirementSitesSidebarField value={value} onSave={async next => { await save(next); setValue(next); }} />;
    }
    render(<ThemeProvider><Preview /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '查看全部所属站点，共 3 项' }));
    fireEvent.click(screen.getByRole('button', { name: '移除所属站点：TR' }));
    expect(save).toHaveBeenCalledExactlyOnceWith(['MAIN', 'AU']);
    expect(screen.queryByRole('listbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '移除所属站点：AU' }));
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => { pending.reject(new Error('save failed')); await pending.promise.catch(() => {}); });
    expect(screen.getByRole('alert').textContent).toContain('保存失败');
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(save.mock.calls[1][0]).toEqual(['MAIN', 'AU']);
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    if (!screen.queryByRole('list', { name: '全部所属站点' })) {
        fireEvent.click(screen.getByRole('button', { name: '查看全部所属站点，共 2 项' }));
    }
    fireEvent.click(screen.getByRole('button', { name: '移除所属站点：AU' }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(3));
    await waitFor(() => expect((screen.getByRole('button', { name: '移除所属站点：主站' }) as HTMLButtonElement).disabled).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: '移除所属站点：主站' }));
    expect(save).toHaveBeenCalledTimes(3);
    width.mockRestore(); rect.mockRestore();
});

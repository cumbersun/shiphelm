import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { RequirementInfoSidebarField } from './RequirementInfoSidebarField';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';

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

function Field({ onSave, controlledSaving }: { onSave: (next: string | string[]) => Promise<void>; controlledSaving: boolean }) {
    const [clientTypes, setClientTypes] = useState<string | string[]>(['web']);
    const [saving, setSaving] = useState(false);
    return <RequirementInfoSidebarField field="clientTypes" value={clientTypes} saving={controlledSaving && saving} onSave={async (next) => {
        setSaving(true);
        try { await onSave(next); setClientTypes(next); } finally { setSaving(false); }
    }} />;
}

it.each([{ value: [] }, { value: ['web'] }])('opening and dismissing unchanged client types does not save ($value)', async ({ value }) => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ThemeProvider><RequirementInfoSidebarField field="clientTypes" value={value} onSave={onSave} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    await screen.findByRole('option', { name: 'Web' });
    act(() => notifyRequirementDetailEditStart());
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onSave).not.toHaveBeenCalled();
});

it.each([true, false])('closes immediately and blocks duplicate saves while pending (external saving=%s)', async (controlledSaving) => {
    const pending = deferred();
    const onSave = vi.fn(() => pending.promise);
    const closeDetail = vi.fn();
    render(<ThemeProvider><div onKeyDown={closeDetail}><Field onSave={onSave} controlledSaving={controlledSaving} /></div></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    fireEvent.click(await screen.findByRole('option', { name: 'APP' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['web', 'APP']));
    expect((screen.getByRole('button', { name: '编辑所属端' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(closeDetail).not.toHaveBeenCalled();
    await act(async () => { pending.resolve(); await pending.promise; });
    expect(screen.getByRole('button', { name: '编辑所属端' }).textContent).toContain('Web');
    expect(screen.getByRole('button', { name: '查看全部所属端，共 2 项' })).toBeTruthy();
    expect(screen.queryByRole('option', { name: '服务端' })).toBeNull();
});

it('retains the submitted draft after failure and permits selecting and retrying once the save settles', async () => {
    const pending = deferred();
    const onSave = vi.fn().mockImplementationOnce(() => pending.promise).mockResolvedValueOnce(undefined);
    render(<ThemeProvider><Field onSave={onSave} controlledSaving={false} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    fireEvent.click(await screen.findByRole('option', { name: 'APP' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['web', 'APP']));
    expect(screen.queryByRole('listbox')).toBeNull();
    await act(async () => { pending.reject(new Error('save failed')); await pending.promise.catch(() => undefined); });
    expect(screen.getByRole('alert').textContent).toBe('保存失败，请重试');
    expect(screen.getByRole('button', { name: '编辑所属端' }).parentElement?.textContent).toContain('APP');
    expect(screen.getByRole('button', { name: '编辑所属端' }).textContent).not.toContain('服务端');
    expect(screen.queryByRole('listbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    fireEvent.click(await screen.findByRole('option', { name: '服务端' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(2));
    expect(onSave.mock.calls[1][0]).toEqual(['web', 'APP', 'BE']);
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(screen.getByRole('button', { name: '编辑所属端' }).textContent).toContain('Web');
    expect(screen.getByRole('button', { name: '查看全部所属端，共 3 项' })).toBeTruthy();
});

it.each([
    ['requirementType', '分类', '其它', '交易产品 / 订单 / 策略', '交易产品/订单/策略'],
    ['complexity', '复杂度', 'L2', 'L3 跨端/跨系统级', 'L3'],
] as const)('%s使用真实菜单重复点击不清空，仍可选择其他值', async (field, label, initial, option, expected) => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ThemeProvider><RequirementInfoSidebarField field={field} value={initial} onSave={onSave} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
    fireEvent.click(await screen.findByRole('option', { name: field === 'complexity' ? 'L2 功能/规则级' : initial }));
    act(() => notifyRequirementDetailEditStart());
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: `编辑${label}` }).textContent).toContain(initial);
    fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
    fireEvent.click(await screen.findByRole('option', { name: option }));
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(expected));
});

it('真实所属端菜单保留最后一项，允许添加后替换', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ThemeProvider><Field onSave={onSave} controlledSaving={false} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '编辑所属端' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Web' }));
    expect(screen.getByRole('button', { name: '编辑所属端' }).textContent).toContain('Web');
    fireEvent.click(screen.getByRole('option', { name: 'APP' }));
    fireEvent.click(screen.getByRole('option', { name: 'Web' }));
    fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['APP']));
});

it.each([
    ['requirementType', '分类', '其它', '交易产品 / 订单 / 策略', '交易产品/订单/策略'],
    ['complexity', '复杂度', 'L2', 'L3 跨端/跨系统级', 'L3'],
] as const)('%s单选立即关闭，慢请求期间防重复，失败在属性旁重试', async (field, label, initial, option, expected) => {
    const pending = deferred();
    const onSave = vi.fn().mockImplementationOnce(() => pending.promise).mockResolvedValueOnce(undefined);
    render(<ThemeProvider><RequirementInfoSidebarField field={field} value={initial} onSave={onSave} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
    fireEvent.click(await screen.findByRole('option', { name: option }));
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    expect(onSave).toHaveBeenCalledExactlyOnceWith(expected);
    expect((screen.getByRole('button', { name: `编辑${label}` }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: `编辑${label}` }));
    expect(onSave).toHaveBeenCalledTimes(1);
    await act(async () => { pending.reject(new Error('offline')); await pending.promise.catch(() => undefined); });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.getByRole('alert').textContent).toBe('保存失败，请重试');
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(2));
    expect(onSave.mock.calls[1][0]).toBe(expected);
    expect(screen.queryByRole('listbox')).toBeNull();
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
});

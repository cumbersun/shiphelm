import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { saveRecentUserPicks } from '@/ui/userPickerOrder';
import { useState } from 'react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, act } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowPropertyField } from './WorkflowPropertyField';
import type { FormValue, RuntimeField } from './runtimeApi';

beforeEach(() => vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const textField = { fieldKey: 'title', label: '名称', formType: 'TEXT' } as RuntimeField;
function mount(field = textField, initial: FormValue = '原值', save = vi.fn().mockResolvedValue(undefined), readOnly = false, autoSave = false) {
    function Harness() {
        const [value, setValue] = useState<FormValue | undefined>(initial);
        return <ThemeProvider><WorkflowPropertyField autoSave={autoSave} field={field} value={value} disabled={false} readOnly={readOnly}
            onRestore={setValue} onSave={next => save(next ?? value)}>
            <input aria-label={field.label} value={String(value ?? '')} onChange={e => setValue(e.target.value)} />
        </WorkflowPropertyField><button>外部操作</button></ThemeProvider>;
    }
    render(<Harness />);
    return save;
}

test('text stays in a shared edit row, ignores IME Enter, and commits on Enter once', async () => {
    const save = mount();
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    const input = screen.getByLabelText('名称');
    expect(input.closest('[data-editing]')).toBeTruthy();
    fireEvent.change(input, { target: { value: '新名称' } });
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
    expect(save).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: 'Enter' });
    await screen.findByRole('button', { name: '编辑名称' });
    expect(save).toHaveBeenCalledExactlyOnceWith('新名称');
});

test('blur saves changed text, unchanged blur makes no request', async () => {
    const save = mount();
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.blur(screen.getByLabelText('名称'), { relatedTarget: screen.getByRole('button', { name: '外部操作' }) });
    expect(save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '离开后保存' } });
    fireEvent.blur(screen.getByLabelText('名称'), { relatedTarget: screen.getByRole('button', { name: '外部操作' }) });
    await screen.findByRole('button', { name: '编辑名称' });
    expect(save).toHaveBeenCalledExactlyOnceWith('离开后保存');
});

test('failed inline save retains draft and Escape cancels without reaching the page', async () => {
    const save = mount(textField, '原值', vi.fn().mockRejectedValue(new Error('网络失败')));
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '保留草稿' } });
    fireEvent.keyDown(screen.getByLabelText('名称'), { key: 'Enter' });
    await screen.findByText('保存失败，修改已保留，请重试');
    expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('保留草稿');
    const pageEscape = vi.fn(); document.addEventListener('keydown', pageEscape);
    fireEvent.keyDown(screen.getByLabelText('名称'), { key: 'Escape' });
    document.removeEventListener('keydown', pageEscape);
    expect(pageEscape).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toContain('原值');
    expect(save).toHaveBeenCalledTimes(1);
});

test('single select saves the selected value immediately with the shared searchable menu', async () => {
    const save = mount({ ...textField, formType: 'SINGLE_SELECT', options: [{ value: 'P1', displayName: '高' }, { value: 'P2', displayName: '中' }] }, 'P2');
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toBe('中');
    expect(screen.getByText('名称').closest('button')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    expect((await screen.findAllByPlaceholderText('搜索名称')).length).toBeGreaterThan(0);
    fireEvent.click(await screen.findByRole('option', { name: '高' }));
    await waitFor(() => expect(save).toHaveBeenCalledExactlyOnceWith('P1'));
    await waitFor(() => expect(screen.queryByRole('option', { name: '高' })).toBeNull());
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toContain('高');
});

test('exclusive multi-select cancels to its initial value without saving', async () => {
    const save = mount({ ...textField, formType: 'MULTI_SELECT', exclusiveOption: 'none', options: [{ value: 'none', displayName: '无' }, { value: 'web', displayName: 'Web' }] }, ['none']);
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Web' }));
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toContain('Web');
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).not.toContain('无');
    fireEvent.keyDown(screen.getByRole('option', { name: 'Web' }), { key: 'Escape' });
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toContain('无');
    expect(save).not.toHaveBeenCalled();
});

test('date selection saves the latest value', async () => {
    const save = mount({ ...textField, formType: 'DATE' }, '2026-10-20');
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '2026-10-21' } });
    await waitFor(() => expect(save).toHaveBeenCalledExactlyOnceWith('2026-10-21'));
});

test('long content opens in a dialog; cancel restores without altering the property row', async () => {
    const save = mount({ ...textField, formType: 'TEXTAREA' });
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    const input = await screen.findByLabelText('名称');
    expect(input.closest('[role=dialog]')).toBeTruthy();
    expect(input.closest('.mantine-Modal-root')?.getAttribute('style')).toContain('--gui-modal-zIndex: 1100');
    expect(screen.getByRole('button', { name: '编辑名称' }).hasAttribute('data-sidebar-field-trigger')).toBe(true);
    fireEvent.change(input, { target: { value: '临时内容' } });
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByLabelText('名称')).toBeNull());
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toContain('原值');
    expect(save).not.toHaveBeenCalled();
});

test('readonly properties have no editing or AI placeholder', () => {
    mount(textField, '原值', undefined, true);
    expect((screen.getByRole('button', { name: '查看名称' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByLabelText('名称')).toBeNull();
    expect(screen.queryByText('AI 建议')).toBeNull();
});

test('description opens a rich-content dialog and cancel restores the original value', async () => {
    const save = mount({ ...textField, fieldKey: 'description', label: '需求描述', formType: 'RICH_TEXT' }, '<p>背景</p><p>详细内容</p>');
    expect(screen.getByText('背景')).toBeTruthy();
    expect(screen.queryByRole('textbox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑需求描述' }));
    const input = await screen.findByRole('textbox');
    expect(input.closest('[role=dialog]')).toBeTruthy();
    fireEvent.change(input, { target: { value: '<p>临时修改</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByRole('textbox')).toBeNull());
    expect(screen.getByText('详细内容')).toBeTruthy();
    expect(save).not.toHaveBeenCalled();
});

test('description renders Markdown formatting in the four-line preview', () => {
    mount({ ...textField, fieldKey: 'description', label: '需求描述', formType: 'RICH_TEXT' }, '# 背景\n\n**重点**\n\n- 第一项\n- 第二项\n- 第三项');
    expect(screen.getByText('背景').tagName).toBe('H1');
    expect(screen.getByText('重点').tagName).toBe('STRONG');
    expect(screen.getByText('第一项').tagName).toBe('LI');
    expect(document.querySelector('.wf-description-preview-content')).toBeTruthy();
});

test('autosaving multi-select closes immediately and shows field loading until the request settles', async () => {
    let resolve!: () => void;
    const save = vi.fn(() => new Promise<void>(done => { resolve = done; }));
    mount({ ...textField, formType: 'MULTI_SELECT', options: [{ value: 'main', displayName: '主站' }, { value: 'au', displayName: 'AU' }] }, ['main'], save, false, true);
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.click(await screen.findByRole('option', { name: 'AU' }));
    fireEvent.keyDown(screen.getAllByPlaceholderText('搜索名称')[0], { key: 'Tab' });
    fireEvent.mouseDown(screen.getByRole('button', { name: '外部操作' }));
    await waitFor(() => expect(save).toHaveBeenCalled());
    expect(screen.queryAllByPlaceholderText('搜索名称')).toHaveLength(0);
    const loading = screen.getByRole('status', { name: '名称保存中' });
    expect(loading.textContent).not.toContain('保存中');
    expect(loading.querySelector('.sr-only')?.textContent).toBe('加载中');
    expect(loading.closest('.sidebar-property-select')?.lastElementChild).toBe(loading);
    expect(loading.closest('[data-sidebar-field-label]')).toBeNull();
    await act(async () => resolve());
    await waitFor(() => expect(screen.queryByRole('status', { name: '名称保存中' })).toBeNull());
});
test('failed background field save remains closed and can be retried without losing the new value', async () => {
    const save = vi.fn().mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(undefined);
    mount(textField, '旧名称', save, false, true);
    fireEvent.click(screen.getByRole('button', { name: '编辑名称' }));
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '新名称' } });
    fireEvent.blur(screen.getByLabelText('名称'));
    fireEvent.click(await screen.findByRole('button', { name: '重试' }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(screen.queryByLabelText('名称')).toBeNull();
    expect(screen.getByRole('button', { name: '编辑名称' }).textContent).toContain('新名称');
});

test('user options show the shared avatar row and retain multi-selection on close', async () => {
    const save = mount({ ...textField, label: '关注人', optionsSource: 'USERS', formType: 'MULTI_SELECT', options: [
        { value: 'alice', displayName: 'Alice', avatarUrl: '/alice.png' },
        { value: 'bob', displayName: 'Bob' },
    ] }, ['alice']);
    fireEvent.click(screen.getByRole('button', { name: '编辑关注人' }));
    const alice = await screen.findByRole('option', { name: /Alice/ });
    const bob = await screen.findByRole('option', { name: /Bob/ });
    expect(alice.querySelector('img')?.getAttribute('src')).toBe('/alice.png');
    expect(alice.querySelector('input')?.checked).toBe(true);
    expect(bob.textContent).toContain('B');
    fireEvent.click(bob);
    expect(bob.querySelector('input')?.checked).toBe(true);
    fireEvent.keyDown(bob, { key: 'Escape' });
    expect(screen.getByRole('button', { name: '编辑关注人' }).textContent).toBe('Alice');
    expect(save).not.toHaveBeenCalled();
});

test.each([false, true])('selected watchers show avatars and names including fallback in readOnly=%s', (readOnly) => {
    const save = mount({ ...textField, label: '关注人', optionsSource: 'USERS', formType: 'MULTI_SELECT', options: [
        { value: 'alice', displayName: 'Alice', avatarUrl: '/alice.png' },
        { value: 'bob', displayName: 'Bob' },
    ] }, ['alice', 'bob'], vi.fn(), readOnly);
    const row = screen.getByLabelText('关注人属性');
    expect(row.querySelector('img')?.getAttribute('src')).toBe('/alice.png');
    expect(row.querySelector('[title="Alice"]')?.textContent).toContain('Alice');
    const bob = row.querySelector('[title="Bob"]');
    expect(bob?.querySelector('[aria-hidden]')?.textContent).toBe('B');
    expect(bob?.textContent).toContain('Bob');
    expect(save).not.toHaveBeenCalled();
});

test('watchers put selected users first and reorder when toggled', async () => {
    mount({ ...textField, label: '关注人', optionsSource: 'USERS', formType: 'MULTI_SELECT', options: [
        { value: 'alice', displayName: 'Alice' },
        { value: 'bob', displayName: 'Bob' },
        { value: 'carol', displayName: 'Carol' },
    ] }, ['carol']);
    fireEvent.click(screen.getByRole('button', { name: '编辑关注人' }));
    const order = () => screen.getAllByRole('option').map(option => option.textContent);
    await screen.findByRole('option', { name: /Carol/ });
    expect(order()).toEqual(['CCarol', 'AAlice', 'BBob']);
    fireEvent.click(screen.getByRole('option', { name: /Bob/ }));
    expect(order()).toEqual(['CCarol', 'BBob', 'AAlice']);
    fireEvent.click(screen.getByRole('option', { name: /Carol/ }));
    expect(order()).toEqual(['BBob', 'AAlice', 'CCarol']);
});


test('watchers share recent picks and search only matching users', async () => {
    const previousUser = useCurrentUserStore.getState().user;
    useCurrentUserStore.setState({ user: { userId: 'watcher-order-test', user_key: 'test', username: 'Test', roles: [], is_super_admin: false } });
    saveRecentUserPicks('watcher-order-test', [{ value: 'recent', label: 'Recent' }]);
    try {
        mount({ ...textField, label: '关注人', optionsSource: 'USERS', formType: 'MULTI_SELECT', options: [
            { value: 'alice', displayName: 'Alice' }, { value: 'bob', displayName: 'Bob' },
        ] }, ['bob']);
        fireEvent.click(screen.getByRole('button', { name: '编辑关注人' }));
        await screen.findByRole('option', { name: /Recent/ });
        expect(screen.getAllByRole('option').map(option => option.textContent)).toEqual(['BBob', 'RRecent', 'AAlice']);
        fireEvent.click(screen.getByRole('option', { name: /Recent/ }));
        const trigger = screen.getByRole('button', { name: '编辑关注人' });
        expect(trigger.querySelector('[title="Bob"]')).toBeTruthy();
        expect(trigger.querySelector('[title="Recent"]')).toBeTruthy();
        fireEvent.change(screen.getAllByPlaceholderText('搜索关注人')[0], { target: { value: 'Alice' } });
        expect(screen.getAllByRole('option').map(option => option.textContent)).toEqual(['AAlice']);
    } finally {
        cleanup();
        useCurrentUserStore.setState({ user: previousUser });
        localStorage.removeItem('codrive:user-picker:recent:watcher-order-test');
    }
});

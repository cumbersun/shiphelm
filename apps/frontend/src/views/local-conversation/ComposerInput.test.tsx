import { editComposer } from './composerTestUtils';
import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, act } from '@testing-library/react';
import { useState } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { ComposerInput, contextTrigger } from './ComposerInput';
import { RequestContextChips, selectionPayload, type RequestContextChoice } from './RequestContextPicker';

const api = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount(send = vi.fn(), workItemID?: string, initialContext: RequestContextChoice = { skills: [] }) {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
    function Harness() {
        const [text, setText] = useState('');
        const [context, change] = useState<RequestContextChoice>(initialContext);
        return <><ComposerInput workItemID={workItemID} aria-label="消息" value={text} onChange={setText} context={context} onContextChange={change} onKeyDown={(e) => { if (e.key === 'Enter') send(text, selectionPayload(context)); }} />
            <RequestContextChips inlineSkills value={context} disabled={false} onChange={change} /></>;
    }
    render(<ThemeProvider><Harness /></ThemeProvider>);
    const input = screen.getByRole('textbox') as HTMLElement;
    fireEvent.focus(input);
    return input;
}
test.each(['email@domain', '/tmp/file', 'https://site', 'foo/bar', 'hello'])('does not trigger for %s', (value) => {
    expect(contextTrigger(value, value.length)).toBeUndefined();
});
test.each([['@', 'agent'], ['hello /', 'skill'], ['hello\n@dev', 'agent']])('detects %s', (value, kind) => {
    expect(contextTrigger(value, value.length)?.kind).toBe(kind);
});
test('slash filters and selects skill, removes only trigger, and sends resource ID', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/package') ? { available: true } : { list: [{ id: 's', name: 'Review', description: 'check code' }, { id: 'b', name: 'Build' }] } }));
    const send = vi.fn(); const input = mount(send);
    await editComposer(input, 'Please /Rev');
    await screen.findByRole('option', { name: /Review/ });
    expect(screen.queryByRole('option', { name: 'Build' })).toBeNull();
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(input.textContent).toBe('Please Review '));
    expect(send).not.toHaveBeenCalled();
    expect(input.querySelector('[data-skill-id="s"]')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '移除 Skill Review' })).toBeNull();
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(send).toHaveBeenCalledWith('Please  ', { skill_ids: ['s'], skill_mentions: [{ skill_id: 's', offset: 7 }] });
});
test('at selects Agent with dependencies using arrows; Escape dismisses without deleting draft', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/context') ? { skills: [{ id: 's', name: 'Inherited' }] } : { list: [{ id: 'a', name: 'Agent A' }, { id: 'b', name: 'Agent B' }] } }));
    const input = mount(); await editComposer(input, '@');
    await screen.findByRole('option', { name: 'Agent A' });
    fireEvent.keyDown(input, { key: 'ArrowDown' }); fireEvent.keyDown(input, { key: 'Enter' });
    await screen.findByRole('button', { name: '移除 Agent Agent B' });
    expect(screen.getByRole('button', { name: '查看已选资源 Inherited' })).toBeTruthy();
    await editComposer(input, '/'); fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull(); expect(input.textContent).toBe('/');
});
test('IME Enter neither selects nor sends; late preflight cannot replace an edited draft', async () => {
    let resolve!: (v: unknown) => void;
    api.get.mockImplementation((url: string) => url.endsWith('/package') ? new Promise((r) => { resolve = r; }) : Promise.resolve({ data: { list: [{ id: 's', name: 'Skill' }] } }));
    const send = vi.fn(); const input = mount(send); await editComposer(input, '/');
    await screen.findByRole('option');
    fireEvent.compositionStart(input); fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
    expect(send).not.toHaveBeenCalled();
    fireEvent.compositionEnd(input);
    fireEvent.click(await screen.findByRole('option'));
    await editComposer(input, 'new draft');
    await act(async () => { resolve({ data: { available: true } }); });
    expect(input.textContent).toBe('new draft');
    expect(screen.queryByRole('button', { name: '移除 Skill Skill' })).toBeNull();
});
test('failed package check keeps draft and shows error', async () => {
    api.get.mockImplementation(async (url: string) => { if (url.endsWith('/package')) throw new Error('package unavailable'); return { data: { list: [{ id: 's', name: 'Skill' }] } }; });
    const input = mount(); await editComposer(input, '/');
    fireEvent.click(await screen.findByRole('option'));
    await screen.findByText(/完整包校验失败/);
    expect(input.textContent).toBe('/');
    expect(screen.queryByRole('button', { name: '移除 Skill Skill' })).toBeNull();
});

test('slash shows skills and task materials and sends selected material ID', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/materials') ? { items: [{ id: 'doc', name: '需求文档' }] } : { list: [{ id: 'skill', name: 'Review' }] } }));
    const send = vi.fn(); const input = mount(send, 'work'); await editComposer(input, '/');
    await screen.findByRole('option', { name: '需求文档' });
    expect(screen.getByRole('option', { name: 'Review' })).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith('/api/execution/work-items/work/materials', { skipErrorToast: true });
    expect(screen.getAllByRole('option').map((item) => item.textContent)).toEqual(['需求文档', 'Review']);
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(input.textContent).toBe(''));
    expect(screen.getByRole('button', { name: '移除资料 需求文档' })).toBeTruthy();
    await editComposer(input, '总结'); fireEvent.keyDown(input, { key: 'Enter' });
    expect(send).toHaveBeenCalledWith('总结', { material_ids: ['doc'] });
});
test('at only lists Agents and never requests task materials', async () => {
    api.get.mockResolvedValue({ data: { list: [{ id: 'a', name: 'Writer' }] } });
    const input = mount(vi.fn(), 'work'); await editComposer(input, '@');
    await screen.findByRole('option', { name: 'Writer' });
    expect(api.get.mock.calls.some(([url]) => url.includes('/materials'))).toBe(false);
});
test('slash filters task material names and disables unavailable or excess selections', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/materials') ? { items: [{ id: 'doc', name: '需求文档' }, { id: 'bad', name: '失效附件', unavailable: '已失效' }] } : { list: [{ id: 's', name: 'Review' }] } }));
    const input = mount(vi.fn(), 'work', { skills: [], materials: Array.from({ length: 8 }, (_, i) => ({ id: String(i), name: String(i) })) });
    await editComposer(input, '/');
    const doc = await screen.findByRole('option', { name: '需求文档' });
    expect(doc.hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('option', { name: /失效附件/ }).hasAttribute('disabled')).toBe(true);
    await editComposer(input, '/需求');
    expect(screen.queryByRole('option', { name: 'Review' })).toBeNull();
    expect(screen.getAllByRole('option')).toHaveLength(1);
});
test('materials failure keeps Skills usable and retry reloads materials', async () => {
    let failed = true;
    api.get.mockImplementation(async (url: string) => {
        if (url.endsWith('/materials')) { if (failed) throw new Error('offline'); return { data: { items: [{ id: 'doc', name: '任务说明' }] } }; }
        return { data: { list: [{ id: 's', name: 'Review' }] } };
    });
    const input = mount(vi.fn(), 'work'); await editComposer(input, '/');
    await screen.findByText(/任务资料读取失败/);
    expect(screen.getByRole('option', { name: 'Review' }).hasAttribute('disabled')).toBe(false);
    failed = false; fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByRole('option', { name: '任务说明' });
});

test('restores an inline skill position and deleting the token removes its resource ID; undo restores it', async () => {
    const send = vi.fn(); const input = mount(send, undefined, { skills: [{ id: 's', name: 'Review', inlineOffset: 0 }] });
    const token = input.querySelector('[data-skill-id="s"]')!;
    expect(token.textContent).toBe('Review');
    expect(screen.queryByRole('button', { name: '移除 Skill Review' })).toBeNull();
    await act(async () => {
        input.focus();
        const range = document.createRange(); range.setStartAfter(token); range.collapse(true);
        window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(range);
        document.dispatchEvent(new Event('selectionchange'));
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    fireEvent.keyDown(input, { key: 'Backspace' });
    await waitFor(() => expect(input.querySelector('[data-skill-id]')).toBeNull());
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(send).toHaveBeenLastCalledWith('', {});
    fireEvent.keyDown(input, { key: 'z', ctrlKey: true });
    await waitFor(() => expect(input.querySelector('[data-skill-id="s"]')).toBeTruthy());
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(send).toHaveBeenLastCalledWith('', { skill_ids: ['s'], skill_mentions: [{ skill_id: 's', offset: 0 }] });
});
test('pasted HTML becomes plain text and cannot forge a Skill token', async () => {
    const send = vi.fn(); const input = mount(send);
    fireEvent.paste(input, { clipboardData: { getData: (format: string) => format === 'text/plain' ? 'Review' : '<span data-skill-id="fake">Review</span>' } });
    await waitFor(() => expect(input.textContent).toBe('Review'));
    expect(input.querySelector('[data-skill-id]')).toBeNull();
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(send).toHaveBeenCalledWith('Review', {});
});

test('inserts a Skill at the caret between existing text without changing surrounding content', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/package') ? { available: true } : { list: [{ id: 's', name: 'Review' }] } }));
    const send = vi.fn(); const input = mount(send);
    await editComposer(input, '前 /Rev 后');
    await act(async () => {
        const range = document.createRange(); range.setStart(input.firstChild!, 6); range.collapse(true);
        window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(range);
        document.dispatchEvent(new Event('selectionchange'));
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    fireEvent.click(await screen.findByRole('option', { name: 'Review' }));
    await waitFor(() => expect(input.textContent).toBe('前 Review  后'));
    expect(input.firstChild?.textContent).toBe('前 ');
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(send).toHaveBeenCalledWith('前   后', { skill_ids: ['s'], skill_mentions: [{ skill_id: 's', offset: 2 }] });
});

test('hides the placeholder while IME text is composing and restores it only when empty', async () => {
    const input = mount();
    expect(input.getAttribute('data-empty')).toBe('true');
    fireEvent.compositionStart(input);
    expect(input.getAttribute('data-empty')).toBe('false');
    await editComposer(input, 'shen');
    expect(input.getAttribute('data-empty')).toBe('false');
    fireEvent.compositionEnd(input);
    await editComposer(input, '审查');
    expect(input.getAttribute('data-empty')).toBe('false');
    await editComposer(input, '');
    expect(input.getAttribute('data-empty')).toBe('true');
    fireEvent.compositionStart(input);
    expect(input.getAttribute('data-empty')).toBe('false');
    fireEvent.compositionEnd(input);
    await waitFor(() => expect(input.getAttribute('data-empty')).toBe('true'));
});

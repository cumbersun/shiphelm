import { readFileSync } from 'node:fs';
import { useState, type ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { ConfigProvider } from 'antd';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { GlobalPreviewModal } from '@/components/GlobalPreviewModal';
import { Dialog } from '@/ui/Dialog';
import { RightDrawer } from '@/ui/RightDrawer';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { RequirementConfirmDialogV5 } from '@/views/requirement-lifecycle/RequirementConfirmDialogV5';
import { CodriveAgentFloatingChrome, CodriveAgentPanel } from './CodriveAgentHost';
import { useAgentOverlayStore } from './store/agentOverlayStore';
import { useLimenSessionStore } from './store/limenSessionStore';

const layerCss = readFileSync('src/views/codrive-agent/agentOverlayLayer.css', 'utf8');

vi.unmock('@gate/popover');
vi.unmock('@gate/gate-ui');
vi.mock('./hooks/useCodriveAgentVisibility', () => ({ useCodriveAgentVisibility: () => true }));
vi.mock('./agentEntryPreference', () => ({ useAgentEntryEnabledForCurrentClient: () => true }));
vi.mock('./telemetry/agentTelemetry', () => ({ trackAgentEvent: vi.fn() }));
vi.mock('./LimenThreadStreamContext', () => {
    const stream = {
        entry: 'floating', assistantId: 'test', legacyAssistantIds: [], isLoading: false,
        messages: [{
            id: 'msg-1', type: 'human', content: '已加载的会话内容',
            additional_kwargs: { files: [{ file_id: 'image-1', path: '/uploads/example.png', filename: 'example.png', size: 68 }] },
        }],
        submit: vi.fn(), stop: vi.fn(), retry: vi.fn(),
    };
    return { useSharedLimenThreadStream: () => stream };
});
vi.mock('@/api/limen/files', () => ({
    fetchLimenThreadFileContent: vi.fn(async () => ({
        encoding: 'base64', truncated: false,
        content: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aDVkAAAAASUVORK5CYII=',
    })),
}));

let stylesheet: HTMLStyleElement;
beforeEach(() => {
    vi.stubGlobal('matchMedia', (media: string) => ({
        media, matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn(),
        addListener: vi.fn(), removeListener: vi.fn(),
    }));
    stylesheet = document.createElement('style');
    stylesheet.textContent = layerCss;
    document.head.append(stylesheet);
    useAgentOverlayStore.getState().resetOverlay();
    useAgentOverlayStore.setState({ draft: '未发送草稿', halfWidthRatio: 0.48 });
    useLimenSessionStore.getState().setThreadId('local-thread');
});
afterEach(() => {
    stylesheet.remove();
    vi.unstubAllGlobals();
});

function renderChrome(children: ReactNode) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <ThemeProvider>
            <ConfigProvider theme={{ token: { motion: false } }}>
                <QueryClientProvider client={client}>
                    <MemoryRouter initialEntries={['/workbench']} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
                        <CodriveAgentPanel />
                        <CodriveAgentFloatingChrome />
                        <GlobalPreviewModal />
                        {children}
                    </MemoryRouter>
                </QueryClientProvider>
            </ConfigProvider>
        </ThemeProvider>,
    );
}

function chromeZIndex(element: HTMLElement) {
    const value = getComputedStyle(element).zIndex;
    // JSDOM matches the stylesheet against the portalled DOM, but does not substitute var() on z-index.
    const variable = /^var\((--[^,]+), (\d+)\)$/.exec(value);
    return Number(variable ? (getComputedStyle(document.body).getPropertyValue(variable[1]) || variable[2]) : value);
}

function sessionPanel() {
    return screen.getByLabelText('Abee 会话（limen）');
}

function startPanel(mode: 'drawer' | 'half') {
    act(() => useAgentOverlayStore.getState().openOverlay());
    if (mode === 'half') fireEvent.click(screen.getByLabelText('展开半屏'));
    return sessionPanel();
}

function DrawerScenario() {
    const [open, setOpen] = useState(false);
    return <>
        <button onClick={() => setOpen(true)}>打开创建表单</button>
        <RightDrawer open onOpenChange={() => undefined} withOverlay={false} zIndex={1002} dataNodeId="task-detail">
            普通任务详情
        </RightDrawer>
        <RightDrawer open={open} onOpenChange={setOpen} closeOnClickOutside={false} zIndex={1002} dataNodeId="test-create">
            {({ close }) => <form onSubmit={(event) => { event.preventDefault(); close(); }}>
                <input aria-label="标题" />
                <select aria-label="优先级"><option>普通</option><option>紧急</option></select>
                <button type="submit">创建</button>
                <button type="button" onClick={close}>取消</button>
            </form>}
        </RightDrawer>
    </>;
}

it.each(['drawer', 'half', 'ball'] as const)('lets the masked creation drawer take priority over %s without replacing Abee', async (mode) => {
    renderChrome(<DrawerScenario />);
    const opener = screen.getByText('打开创建表单');
    const chrome = mode === 'ball' ? screen.getByLabelText('打开 Abee').parentElement! : startPanel(mode);
    const originalGeometry = [chrome.style.left, chrome.style.top, chrome.style.width, chrome.style.height];
    const detail = document.querySelector<HTMLElement>('[data-node-id="task-detail"]')!;
    const originalLayer = chromeZIndex(chrome);
    expect(originalLayer).toBeGreaterThan(Number(detail.style.zIndex));

    opener.focus();
    fireEvent.click(opener);
    const form = document.querySelector<HTMLElement>('[data-node-id="test-create"]')!;
    expect(document.body.contains(form)).toBe(true);
    const mask = document.querySelector<HTMLElement>('[data-agent-modal-priority="true"]')!;
    expect(chromeZIndex(chrome)).toBeLessThan(Number(mask.style.zIndex));
    expect(Number(mask.style.zIndex)).toBeLessThan(Number(form.style.zIndex));
    const field = await screen.findByRole('textbox', { name: '标题' });
    field.focus();
    expect(document.activeElement).toBe(field);
    fireEvent.change(field, { target: { value: '仅本地草稿' } });
    fireEvent.change(screen.getByRole('combobox', { name: '优先级' }), { target: { value: '紧急' } });
    expect(screen.getByRole('combobox', { name: '优先级' })).toHaveProperty('value', '紧急');
    const create = screen.getByRole('button', { name: '创建' });
    if (mode === 'drawer') fireEvent.click(create);
    else if (mode === 'half') fireEvent.keyDown(field, { key: 'Escape' });
    else fireEvent.click(screen.getByRole('button', { name: '取消' }));

    await waitFor(() => expect(form.isConnected).toBe(false));
    expect(chrome.isConnected).toBe(true);
    expect(chromeZIndex(chrome)).toBe(originalLayer);
    expect([chrome.style.left, chrome.style.top, chrome.style.width, chrome.style.height]).toEqual(originalGeometry);
    expect(useAgentOverlayStore.getState()).toMatchObject({
        open: mode !== 'ball', mode: mode === 'half' ? 'half' : 'drawer', draft: '未发送草稿', halfWidthRatio: 0.48,
    });
    expect(useLimenSessionStore.getState().threadId).toBe('local-thread');
    if (mode !== 'ball') expect(screen.getByText('已加载的会话内容')).toBeTruthy();
});

it('yields to the shared Dialog and the existing requirement confirmation marker only while open', async () => {
    function Scenario() {
        const [confirm, setConfirm] = useState(false);
        return <>
            <Dialog>
                <Dialog.Trigger><button>编辑</button></Dialog.Trigger>
                <Dialog.Content title="编辑字段"><Dialog.Close><button>取消编辑</button></Dialog.Close></Dialog.Content>
            </Dialog>
            <button onClick={() => setConfirm(true)}>切换类型</button>
            <RequirementConfirmDialogV5 open={confirm} onOpenChange={setConfirm} title="确认切换" confirmText="确认" onConfirm={() => undefined} />
        </>;
    }
    renderChrome(<Scenario />);
    const chrome = startPanel('drawer');
    const normalLayer = chromeZIndex(chrome);
    fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
    const popup = (await screen.findByRole('button', { name: '重置对话框' })).closest<HTMLElement>('[role="dialog"]')!;
    expect(chromeZIndex(popup)).toBeGreaterThan(normalLayer);
    expect(chromeZIndex(popup)).toBeLessThan(APP_OVERLAY_Z_INDEX.globalNavigation);

    fireEvent.click(screen.getByRole('button', { name: '编辑' }));
    await waitFor(() => expect(chromeZIndex(chrome)).toBeLessThan(normalLayer));
    if (popup.isConnected) expect(chromeZIndex(popup)).toBe(chromeZIndex(chrome));
    fireEvent.click(await screen.findByRole('button', { name: '取消编辑' }));
    await waitFor(() => expect(chromeZIndex(chrome)).toBe(normalLayer));

    fireEvent.click(screen.getByRole('button', { name: '切换类型' }));
    await waitFor(() => expect(chromeZIndex(chrome)).toBeLessThan(normalLayer));
    fireEvent.click(await screen.findByRole('button', { name: /^取\s*消$/ }));
    await waitFor(() => expect(chromeZIndex(chrome)).toBe(normalLayer));
});

it('keeps the independent Abee image preview above the chrome with a working close control', async () => {
    renderChrome(null);
    const chrome = startPanel('drawer');
    const thumbnail = await screen.findByRole('button', { name: '预览 example.png' });
    fireEvent.click(thumbnail);
    const close = await screen.findByRole('button', { name: '关闭 example.png 预览' });
    const preview = close.closest<HTMLElement>('[style*="--gui-modal-zIndex"]')!;
    const previewLayer = Number(preview.style.getPropertyValue('--gui-modal-zIndex'));
    expect(previewLayer).toBeGreaterThan(chromeZIndex(chrome));
    expect(previewLayer).toBeGreaterThan(APP_OVERLAY_Z_INDEX.agentPopup);
    expect(APP_OVERLAY_Z_INDEX.globalNavigation).toBeGreaterThan(APP_OVERLAY_Z_INDEX.agentPopup);
    fireEvent.click(close);
    await waitFor(() => expect(close.isConnected).toBe(false));
    expect(chrome.isConnected).toBe(true);
});

it('keeps Abee above a transparent detail backdrop while the object preview stays open', async () => {
    renderChrome(<RightDrawer open onOpenChange={() => undefined} allowAgentCompanion withOverlay
        overlayStyle={{ background: 'transparent' }} zIndex={1002} dataNodeId="workbench-detail">
        <span>当前缺陷</span>
    </RightDrawer>);
    const panel = startPanel('drawer');
    const detail = document.querySelector<HTMLElement>('[data-node-id="workbench-detail"]')!;
    expect(chromeZIndex(panel)).toBeGreaterThan(Number(detail.style.zIndex));
    expect(document.querySelector('[data-agent-modal-priority="true"]')).toBeNull();
    expect(detail.textContent).toContain('当前缺陷');
});

it('marks the portalled chat menu and confirmation as companion interactions', async () => {
    renderChrome(<RightDrawer open onOpenChange={() => undefined} allowAgentCompanion withOverlay
        zIndex={1002}><span>当前需求</span></RightDrawer>);
    const panel = startPanel('drawer');
    fireEvent.click(panel.querySelector<HTMLButtonElement>('button[aria-label="更多操作"]')!);
    const clear = await screen.findByRole('button', { name: '清空当前对话' });
    expect(clear.closest('.agent-companion-portal')).toBeTruthy();
    fireEvent.mouseDown(clear);
    fireEvent.click(clear);
    const confirm = await screen.findByRole('button', { name: '确认清空' });
    expect(confirm.closest('.agent-companion-portal')).toBeTruthy();
});

import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider, showNotification } from '@gate/gate-ui';
import { copyText } from '@/utils/clipboard';
import { ListTitleCell } from './ListTitleCell';
import { RequirementTitleCell } from './RequirementTitleCell';

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }));
let textWidth = 300;
let availableWidth = 100;
let resized: () => void;
const href = '/project-space/requirements/req-a?spaceId=space-a';
const openDetails = vi.fn();
function mount() {
    return render(<ThemeProvider><div onClick={openDetails}>
        <RequirementTitleCell title="完整需求名称" href={href} />
    </div></ThemeProvider>);
}
beforeEach(() => {
    textWidth = 300; availableWidth = 100;
    vi.clearAllMocks();
    vi.mocked(copyText).mockResolvedValue(true);
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) { return this.classList.contains('truncate') ? textWidth : 0; });
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) { return this.classList.contains('truncate') ? availableWidth : 0; });
    vi.stubGlobal('ResizeObserver', class { constructor(private callback: () => void) {} observe(target: Element) { if (target.classList.contains('truncate')) resized = this.callback; } unobserve() {} disconnect() {} });
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('shows the full title only when overflowing and closes on Escape without moving focus', async () => {
    const user = userEvent.setup();
    mount();
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe('完整需求名称');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('link'));
    expect(openDetails).not.toHaveBeenCalled();
});

it('delays the hover tooltip so passing over the list does not flash it', () => {
    vi.useFakeTimers();
    try {
        mount();
        const link = screen.getByRole('link');
        fireEvent.mouseEnter(link);
        act(() => { vi.advanceTimersByTime(300); });
        expect(screen.queryByRole('tooltip')).toBeNull();
        fireEvent.mouseLeave(link);
        act(() => { vi.advanceTimersByTime(1200); });
        expect(screen.queryByRole('tooltip')).toBeNull();
        fireEvent.mouseEnter(link);
        act(() => { vi.advanceTimersByTime(1199); });
        expect(screen.queryByRole('tooltip')).toBeNull();
        act(() => { vi.advanceTimersByTime(1); });
        expect(screen.getByRole('tooltip').textContent).toBe('完整需求名称');
    } finally {
        vi.useRealTimers();
    }
});

it('rechecks overflow on column resize and does not show a native title', async () => {
    const user = userEvent.setup();
    textWidth = 60;
    mount();
    await user.tab();
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(screen.getByRole('link').getAttribute('title')).toBeNull();
    act(() => { availableWidth = 40; resized(); });
    expect(await screen.findByRole('tooltip')).toBeTruthy();
    act(() => { availableWidth = 400; resized(); });
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

it('cancels a pending hover tooltip on Escape and on title replacement', () => {
    vi.useFakeTimers();
    try {
        const view = mount();
        fireEvent.mouseEnter(screen.getByRole('link'));
        fireEvent.keyDown(screen.getByRole('link'), { key: 'Escape' });
        act(() => { vi.advanceTimersByTime(1200); });
        expect(screen.queryByRole('tooltip')).toBeNull();
        fireEvent.mouseEnter(screen.getByRole('link'));
        view.rerender(<ThemeProvider><RequirementTitleCell title="替换后的需求" href={href} /></ThemeProvider>);
        act(() => { vi.advanceTimersByTime(1200); });
        expect(screen.queryByRole('tooltip')).toBeNull();
    } finally {
        vi.useRealTimers();
    }
});

it('copies the absolute detail link by keyboard without opening details', async () => {
    const user = userEvent.setup();
    mount();
    await user.tab();
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '复制需求链接：完整需求名称' }));
    await user.keyboard('{Enter}');
    expect(copyText).toHaveBeenCalledWith(new URL(href, window.location.origin).href);
    expect(openDetails).not.toHaveBeenCalled();
    expect(screen.getByRole('status').textContent).toBe('已复制需求链接');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

it('retains normal detail clicks and native modified-click navigation, with no nested buttons', async () => {
    const user = userEvent.setup();
    mount();
    const link = screen.getByRole('link');
    expect(link.getAttribute('href')).toBe(href);
    expect(link.querySelector('button')).toBeNull();
    await user.click(link);
    expect(openDetails).toHaveBeenCalledTimes(1);
    openDetails.mockClear();
    fireEvent.click(link, { ctrlKey: true });
    expect(openDetails).not.toHaveBeenCalled();
});

it('shows copy failure and allows retry without changing the title', async () => {
    const user = userEvent.setup();
    vi.mocked(copyText).mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    mount();
    await user.click(screen.getByRole('button'));
    expect(showNotification).toHaveBeenCalledWith({ type: 'error', message: '链接复制失败，请重试' });
    expect(screen.getByRole('link').textContent).toBe('完整需求名称');
    await user.click(screen.getByRole('button'));
    expect(screen.getByRole('status').textContent).toBe('已复制需求链接');
});

it('uses an isolated keyboard action without inventing a URL or copy entry for a directory', async () => {
    const onOpen = vi.fn();
    const user = userEvent.setup();
    render(<ThemeProvider><div onClick={openDetails}><ListTitleCell title="目录完整名称" onOpen={onOpen} /></div></ThemeProvider>);
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.getAllByRole('button')).toHaveLength(1);
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe('目录完整名称');
    await user.keyboard('{Escape}{Enter}');
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(openDetails).not.toHaveBeenCalled();
});

it('uses the business label and calls an explicit open handler only once', async () => {
    const onOpen = vi.fn();
    const user = userEvent.setup();
    render(<ThemeProvider><div onClick={openDetails}><ListTitleCell title="项目名称" href="/project-space/projects/a" entityLabel="项目" onOpen={onOpen} /></div></ThemeProvider>);
    await user.click(screen.getByRole('link'));
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(openDetails).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('link'), { metaKey: true });
    expect(onOpen).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('button', { name: '复制项目链接：项目名称' }));
    expect(copyText).toHaveBeenCalledWith(new URL('/project-space/projects/a', location.origin).href);
});

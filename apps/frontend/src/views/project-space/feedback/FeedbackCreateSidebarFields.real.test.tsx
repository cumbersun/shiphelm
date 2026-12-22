import { useState } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import { RightDrawer } from '@/ui/RightDrawer';
import { FeedbackSidebarSelectField } from './FeedbackCreateSidebarFields';

// Portal focus and bubbling must be tested with the actual Gate components.
vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');
beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});

it('新建协作业务线 Esc 关闭级联并保留已选值，不连带关闭表单', async () => {
    const close = vi.fn();
    function Form() {
        const [ids, setIds] = useState<string[]>([]);
        return <ThemeProvider><RightDrawer open onOpenChange={close}>
            <input aria-label="反馈草稿" defaultValue="保留标题" />
            <FeedbackSidebarSelectField label="协作业务线" multiple value={ids} disabled={false}
                businessOptions={[{ value: 'one', label: '业务线一' }]} onChange={setIds} />
            <output aria-label="业务线草稿">{ids.join(',')}</output>
        </RightDrawer></ThemeProvider>;
    }
    render(<Form />);
    await act(async () => { await new Promise(requestAnimationFrame); });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: '选择协作业务线' }));
    await user.click(await screen.findByRole('button', { name: '业务线一' }));
    fireEvent.keyDown(screen.getByPlaceholderText('搜索业务线'), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull());
    expect(close).not.toHaveBeenCalled();
    expect(screen.getByLabelText('反馈草稿')).toHaveProperty('value', '保留标题');
    expect(screen.getByLabelText('业务线草稿').textContent).toBe('one');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '选择协作业务线' }));
});

it.each([false, true])('Escape closes the site menu after an option click, retaining the form and draft (deselect=%s)', async (deselect) => {
    const close = vi.fn();
    function Form() {
        const [sites, setSites] = useState<string[]>([]);
        return <ThemeProvider><RightDrawer open onOpenChange={close}>
            <input aria-label="反馈草稿" defaultValue="保留的反馈标题" />
            <FeedbackSidebarSelectField label="所属站点" multiple value={sites} disabled={false}
                options={[{ value: 'MAIN', label: '主站' }]} onChange={setSites} />
            <output aria-label="站点草稿">{sites.join(',')}</output>
        </RightDrawer></ThemeProvider>;
    }
    const user = userEvent.setup();
    render(<Form />);
    await user.click(await screen.findByRole('button', { name: '选择所属站点' }));
    const option = await screen.findByRole('option', { name: '主站' });
    await user.click(option);
    if (deselect) await user.click(option);
    // Gate leaves focus on its option/portal after a pointer selection.
    option.focus();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('option', { name: '主站' })).toBeNull());
    expect(close).not.toHaveBeenCalled();
    expect(screen.getByLabelText('反馈草稿')).toHaveProperty('value', '保留的反馈标题');
    expect(screen.getByLabelText('站点草稿').textContent).toBe(deselect ? '' : 'MAIN');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '选择所属站点' })));
    // The next Escape belongs to the drawer once the field menu is gone.
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
    expect(close).toHaveBeenCalledWith(false);
});

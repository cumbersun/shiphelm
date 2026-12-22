import { useState } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import { RightDrawer } from './RightDrawer';
import { MultiCascaderSelect } from './MultiCascaderSelect';

vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');
beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false,
        addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
});

it.each([false, true])('新建多选级联 Esc 优先于真实抽屉，保留字段草稿（Portal=%s）', async (portal) => {
    const closeForm = vi.fn();
    const change = vi.fn();
    function Form() {
        const [selected, setSelected] = useState(['one']);
        return <ThemeProvider><RightDrawer open onOpenChange={closeForm}>
            <input aria-label="名称草稿" defaultValue="保留标题" />
            <MultiCascaderSelect options={[{ value: 'one', label: '业务线一' }, { value: 'two', label: '业务线二' }]}
                value={selected} onChange={(value) => { change(value); setSelected(value); }} withinPortal={portal} captureEscape
                data-testid="picker" searchable searchPlaceholder="搜索业务线"
                targetComponent={(props) => <button aria-expanded={props.dropdownOpened}
                    onClick={props.onClick}>选择业务线</button>} />
            <output aria-label="业务线草稿">{selected.join(',')}</output>
        </RightDrawer></ThemeProvider>;
    }
    const user = userEvent.setup();
    render(<Form />);
    await act(async () => { await new Promise(requestAnimationFrame); });
    await user.click(screen.getByRole('button', { name: '选择业务线' }));
    const search = await screen.findByPlaceholderText('搜索业务线');
    fireEvent.keyDown(search, { key: 'Escape', isComposing: true });
    expect(screen.getByTestId('picker-panel')).toBeTruthy();
    fireEvent.keyDown(search, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('picker-panel')).toBeNull());
    expect(closeForm).not.toHaveBeenCalled();
    expect(change).not.toHaveBeenCalled();
    expect(screen.getByLabelText('名称草稿')).toHaveProperty('value', '保留标题');
    expect(screen.getByLabelText('业务线草稿').textContent).toBe('one');
    await user.click(screen.getByRole('button', { name: '选择业务线' }));
    fireEvent.keyDown(document.body, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('picker-panel')).toBeNull());
    expect(closeForm).not.toHaveBeenCalled();
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(closeForm).toHaveBeenCalledWith(false);
});

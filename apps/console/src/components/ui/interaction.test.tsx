import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { useState } from 'react';
import { IconButton } from './icon-button';
import { IconRefresh } from './icons';
import { Disclosure } from './disclosure';
import { Dialog } from './dialog';

it('shows accessible icon help on keyboard focus, dismisses on Escape and activation', async () => {
    const user = userEvent.setup();
    render(<IconButton label="刷新"><IconRefresh /></IconButton>);
    await user.tab();
    expect((await screen.findByRole('tooltip')).textContent).toBe('刷新');
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '刷新' }));
    await user.tab();
    await user.tab({ shift: true });
    await screen.findByRole('tooltip');
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('tooltip')).toBeNull();
});
it('does not show hover help immediately or retain it when disabled', async () => {
    const user = userEvent.setup();
    const view = render(<IconButton label="刷新"><IconRefresh /></IconButton>);
    await user.hover(screen.getByRole('button'));
    expect(screen.queryByRole('tooltip')).toBeNull();
    await screen.findByRole('tooltip');
    view.rerender(<IconButton label="刷新" disabled><IconRefresh /></IconButton>);
    expect(screen.queryByRole('tooltip')).toBeNull();
});
it('expands by keyboard without submitting its form or leaving hidden controls in the tab order', async () => {
    const user = userEvent.setup();
    render(<form><Disclosure title="更多设置"><input aria-label="设置值" /></Disclosure><button type="button">下一步</button></form>);
    await user.tab();
    await user.keyboard('{Enter}');
    expect(screen.getByRole('button', { name: '更多设置' }).getAttribute('aria-expanded')).toBe('true');
    await user.tab();
    expect(document.activeElement).toBe(screen.getByLabelText('设置值'));
    await user.tab({ shift: true });
    await user.keyboard(' ');
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '下一步' }));
});
it('restores focus and cleans up a closed sheet before reopening it', async () => {
    const user = userEvent.setup();
    function Example() {
        const [mounted, setMounted] = useState(false);
        return <><button onClick={() => setMounted(true)}>打开表单</button>{mounted && <Sheet onClosed={() => setMounted(false)} />}</>;
    }
    function Sheet({ onClosed }: { onClosed: () => void }) {
        const [open, setOpen] = useState(true);
        return <Dialog title="测试表单" sheet open={open} onOpenChange={setOpen} onAfterClose={onClosed}><input aria-label="名称" /></Dialog>;
    }
    render(<Example />);
    await user.click(screen.getByRole('button', { name: '打开表单' }));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '打开表单' })));
    await user.keyboard('{Enter}');
    expect(screen.getByRole('dialog', { name: '测试表单' })).toBeTruthy();
});

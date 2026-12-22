import { StrictMode, useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { RightDrawer } from './RightDrawer';

vi.unmock('@gate/popover');

describe('RightDrawer with Gate layers', () => {
    it('exposes the visible drawer to assistive tools while hiding the page', async () => {
        render(<RightDrawer open onOpenChange={() => undefined}><button>accessible action</button></RightDrawer>);
        await waitFor(() => expect(screen.getByRole('button', { name: 'accessible action' })).toBeTruthy());
        expect(screen.getByRole('button', { name: 'accessible action' }).closest('[aria-hidden="true"]')).toBeNull();
    });

    it('allows Escape even when outside click dismissal is disabled', async () => {
        function Scenario() {
            const [open, setOpen] = useState(true);
            return <RightDrawer open={open} closeOnClickOutside={false} onOpenChange={setOpen}><input aria-label="task field" /></RightDrawer>;
        }
        render(<Scenario />);
        fireEvent.keyDown(screen.getByLabelText('task field'), { key: 'Escape' });
        await waitFor(() => expect(screen.queryByLabelText('task field')).toBeNull());
    });

    it('restores page accessibility after closing in StrictMode', async () => {
        const container = document.createElement('div');
        document.body.appendChild(container);
        const tree = (open: boolean) => (
            <StrictMode><RightDrawer open={open} onOpenChange={() => undefined}>
                <button>drawer action</button>
            </RightDrawer></StrictMode>
        );
        const view = render(tree(true), { container });
        await waitFor(() => expect(document.querySelector('[data-right-drawer-content]')?.getAttribute('style')).toContain('translateX(calc(0% + 0px))'));
        view.rerender(tree(false));
        await waitFor(() => expect(document.querySelector('[data-right-drawer-content]')).toBeNull());
        expect(container.getAttribute('aria-hidden')).not.toBe('true');
        view.unmount();
        container.remove();
    });
    it('keeps the page hidden until nested drawers leave and preserves pre-existing aria-hidden', async () => {
        const container = document.createElement('div');
        const previouslyHidden = document.createElement('div');
        previouslyHidden.setAttribute('aria-hidden', 'true');
        document.body.append(container, previouslyHidden);
        const tree = (parentOpen: boolean, childOpen: boolean) => (
            <RightDrawer open={parentOpen} onOpenChange={() => undefined} dataNodeId="parent">
                <button>parent action</button>
                <RightDrawer open={childOpen} onOpenChange={() => undefined} dataNodeId="child">
                    <button>child action</button>
                </RightDrawer>
            </RightDrawer>
        );
        const view = render(tree(true, true), { container });
        await waitFor(() => expect(document.querySelector('[data-node-id="child"]')?.getAttribute('style')).toContain('translateX(calc(0% + 0px))'));
        await waitFor(() => expect(screen.getByRole('button', { name: 'child action' })).toBeTruthy());
        expect(screen.queryByRole('button', { name: 'parent action' })).toBeNull();
        view.rerender(tree(true, false));
        await waitFor(() => expect(document.querySelector('[data-node-id="child"]')).toBeNull());
        expect(container.getAttribute('aria-hidden')).toBe('true');
        expect(document.querySelector('[data-node-id="parent"]')).toBeTruthy();
        await waitFor(() => expect(screen.getByRole('button', { name: 'parent action' })).toBeTruthy());
        view.rerender(tree(false, false));
        await waitFor(() => expect(document.querySelector('[data-right-drawer-content]')).toBeNull());
        await waitFor(() => expect(container.getAttribute('aria-hidden')).toBeNull());
        expect(previouslyHidden.getAttribute('aria-hidden')).toBe('true');
        view.unmount();
        container.remove();
        previouslyHidden.remove();
    });

});

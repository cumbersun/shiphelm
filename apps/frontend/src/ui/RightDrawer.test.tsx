import { afterEach, describe, expect, it, vi } from 'vitest';
import { useEffect, useRef, type CSSProperties, type HTMLAttributes, type ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { RightDrawer } from './RightDrawer';

const motionPreference = vi.hoisted(() => ({ reduced: false }));
const originalDesktop = Object.getOwnPropertyDescriptor(window, 'aicpDesktop');
afterEach(() => {
    if (originalDesktop) Object.defineProperty(window, 'aicpDesktop', originalDesktop);
    else Reflect.deleteProperty(window, 'aicpDesktop');
});
vi.mock('framer-motion', async (importOriginal) => ({
    ...await importOriginal<typeof import('framer-motion')>(),
    useReducedMotion: () => motionPreference.reduced,
}));

vi.mock('@gate/popover', async () => {
    const { forwardRef } = await import('react');
    function DrawerRoot({
        opened,
        disableAnimation,
        onOpenChange,
        children,
    }: {
        opened: boolean;
        disableAnimation?: boolean;
        onOpenChange?: (open: boolean) => void;
        children?: ReactNode;
    }) {
        return opened ? (
            <div data-testid="drawer-root" data-disable-animation={disableAnimation ? 'true' : 'false'}>
                <button type="button" data-testid="drawer-dismiss" onClick={() => onOpenChange?.(false)}>
                    dismiss
                </button>
                {children}
            </div>
        ) : null;
    }

    function DrawerPortal({ children }: { children?: ReactNode }) {
        return <div data-testid="drawer-portal">{children}</div>;
    }

    const DrawerOverlay = forwardRef<HTMLDivElement, { style?: CSSProperties }>(({ style }, ref) => (
        <div ref={ref} data-testid="drawer-overlay" style={style} />
    ));

    const DrawerContent = forwardRef<HTMLDivElement, HTMLAttributes<HTMLDivElement>>(({
        children,
        style,
        ...rest
    }, ref) => {
        return (
            <div ref={ref} data-testid="drawer-content" style={style} {...rest}>
                {children}
            </div>
        );
    });

    return { DrawerRoot, DrawerPortal, DrawerOverlay, DrawerContent };
});

describe('RightDrawer', () => {
    it('renders content above the overlay with explicit z-indexes', () => {
        render(
            <RightDrawer open onOpenChange={() => undefined} width="640px" zIndex={120} dataNodeId="node:1">
                <div>drawer body</div>
            </RightDrawer>,
        );

        const overlay = screen.getByTestId('drawer-overlay');
        const content = screen.getByTestId('drawer-content');
        const root = screen.getByTestId('drawer-root');

        expect(overlay.style.zIndex).toBe('120');
        expect(content.style.zIndex).toBe('121');
        expect(root.getAttribute('data-disable-animation')).toBe('true');
        expect(content.style.width).toBe('640px');
        expect(content.getAttribute('data-node-id')).toBe('node:1');
        expect(content.hasAttribute('data-right-drawer-content')).toBe(true);
        expect(screen.getByText('drawer body')).toBeTruthy();
    });

    it('does not leave opening focus on a header icon button', () => {
        function FocusHeaderButton() {
            const button = useRef<HTMLButtonElement>(null);
            useEffect(() => { button.current?.focus(); }, []);
            return <div className="detail-header-actions"><button ref={button} type="button" aria-label="关闭新建任务">x</button></div>;
        }

        render(
            <RightDrawer open onOpenChange={() => undefined}>
                <FocusHeaderButton />
            </RightDrawer>,
        );

        expect(document.activeElement).toBe(screen.getByTestId('drawer-content'));
    });

    it('moves a header icon focus that arrives after the drawer mounts', async () => {
        function FocusHeaderButtonLater() {
            const button = useRef<HTMLButtonElement>(null);
            useEffect(() => {
                const timer = window.setTimeout(() => button.current?.focus(), 0);
                return () => window.clearTimeout(timer);
            }, []);
            return <div className="detail-header-actions"><button ref={button} type="button" aria-label="关闭新建任务">x</button></div>;
        }

        render(
            <RightDrawer open onOpenChange={() => undefined}>
                <FocusHeaderButtonLater />
            </RightDrawer>,
        );

        await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('drawer-content')));
    });

    it('passes a close helper to render-prop children', () => {
        const changes: boolean[] = [];

        render(
            <RightDrawer open onOpenChange={(open) => changes.push(open)}>
                {({ close }) => <button type="button" onClick={close}>close</button>}
            </RightDrawer>,
        );

        screen.getByText('close').click();
        expect(changes).toEqual([false]);
    });

    it('does not treat a click on removable drawer content as an outside click', () => {
        const changes: boolean[] = [];

        render(
            <RightDrawer open onOpenChange={(open) => changes.push(open)}>
                <button
                    type="button"
                    onClick={() => screen.getByTestId('drawer-dismiss').click()}
                >
                    remove pill
                </button>
            </RightDrawer>,
        );

        screen.getByText('remove pill').click();
        expect(changes).toEqual([]);
    });

    it('ignores overlay dismiss when closeOnClickOutside is false', () => {
        const changes: boolean[] = [];

        render(
            <RightDrawer open closeOnClickOutside={false} onOpenChange={(open) => changes.push(open)}>
                <div>drawer body</div>
            </RightDrawer>,
        );

        screen.getByTestId('drawer-dismiss').click();
        expect(changes).toEqual([]);
    });

    it('keeps Escape inside the drawer when closeOnEscape is false', () => {
        const outerEscape = vi.fn();
        document.addEventListener('keydown', outerEscape);

        render(
            <RightDrawer open closeOnEscape={false} onOpenChange={() => undefined}>
                <input aria-label="drawer input" />
            </RightDrawer>,
        );

        fireEvent.keyDown(screen.getByLabelText('drawer input'), { key: 'Escape' });
        document.removeEventListener('keydown', outerEscape);

        expect(outerEscape).not.toHaveBeenCalled();
    });

    it('does not render overlay when withOverlay is false', () => {
        render(
            <RightDrawer open withOverlay={false} onOpenChange={() => undefined}>
                <div>drawer body</div>
            </RightDrawer>,
        );

        expect(screen.queryByTestId('drawer-overlay')).toBeNull();
        expect(screen.getByText('drawer body')).toBeTruthy();
    });

    it('supports a transparent click-away overlay', () => {
        render(
            <RightDrawer
                open
                overlayStyle={{ background: 'transparent' }}
                onOpenChange={() => undefined}
            >
                <div>drawer body</div>
            </RightDrawer>,
        );

        expect(screen.getByTestId('drawer-overlay').style.background).toBe('transparent');
    });

    it('retains the last content and fullscreen size until exit completes', async () => {
        const { rerender } = render(
            <RightDrawer open onOpenChange={() => undefined} width="calc(100vw - 24px)">
                <input aria-label="draft" defaultValue="unsaved draft" />
            </RightDrawer>,
        );
        const panel = screen.getByTestId('drawer-content');
        await waitFor(() => expect(panel.style.transform).toBe('translateX(calc(0% + 0px))'));
        rerender(<RightDrawer open={false} onOpenChange={() => undefined} width="640px">{null}</RightDrawer>);

        expect(screen.getByLabelText('draft')).toBeTruthy();
        expect(panel.style.width).toBe('calc(100vw - 24px)');
        expect(panel.dataset.drawerMotion).toBe('exiting');
        await waitFor(() => expect(screen.queryByTestId('drawer-content')).toBeNull());
    });

    it('keeps a reopened drawer mounted when the previous exit would finish', async () => {
        const { rerender } = render(<RightDrawer open onOpenChange={() => undefined}>first</RightDrawer>);
        rerender(<RightDrawer open={false} onOpenChange={() => undefined}>{null}</RightDrawer>);
        expect(screen.getByText('first')).toBeTruthy();
        rerender(<RightDrawer open onOpenChange={() => undefined}>second</RightDrawer>);
        await act(() => new Promise((resolve) => setTimeout(resolve, 350)));
        expect(screen.getByText('second')).toBeTruthy();
        expect(screen.getByTestId('drawer-content').dataset.drawerMotion).toBe('present');
    });

    it('blocks duplicate actions while exiting and restores focus after exit', async () => {
        const changes = vi.fn();
        const submit = vi.fn();
        const trigger = document.createElement('button');
        document.body.appendChild(trigger);
        trigger.focus();
        const body = <button onClick={submit}>save draft</button>;
        const { rerender } = render(<RightDrawer open onOpenChange={changes}>{body}</RightDrawer>);
        screen.getByText('save draft').focus();
        rerender(<RightDrawer open={false} onOpenChange={changes}>{null}</RightDrawer>);
        fireEvent.click(screen.getByText('save draft'));
        fireEvent.click(screen.getByTestId('drawer-dismiss'));
        expect(submit).not.toHaveBeenCalled();
        expect(changes).not.toHaveBeenCalled();
        await waitFor(() => expect(screen.queryByTestId('drawer-content')).toBeNull());
        expect(document.activeElement).toBe(trigger);
        trigger.remove();
    });

    it('returns focus to a stable control after the original trigger unmounts', async () => {
        const trigger = document.createElement('button');
        document.body.appendChild(trigger);
        trigger.focus();
        const onOpenChange = vi.fn();
        const getReturnFocusTarget = () => screen.getByRole('button', { name: 'expand chart' });
        const drawer = (open: boolean) => <>
            <button>expand chart</button>
            <RightDrawer open={open} onOpenChange={onOpenChange} getReturnFocusTarget={getReturnFocusTarget}>
                <button>close records</button>
            </RightDrawer>
        </>;
        const { rerender } = render(drawer(true));
        trigger.remove();
        screen.getByRole('button', { name: 'close records' }).focus();
        rerender(drawer(false));
        await waitFor(() => expect(document.activeElement).toBe(getReturnFocusTarget()));
    });

    it('respects reduced motion without sliding or delaying exit', async () => {
        motionPreference.reduced = true;
        try {
            const { rerender } = render(<RightDrawer open onOpenChange={() => undefined}>reduced motion</RightDrawer>);
            expect(screen.getByTestId('drawer-content').style.transform).toBe('translateX(calc(0% + 0px))');
            rerender(<RightDrawer open={false} onOpenChange={() => undefined}>{null}</RightDrawer>);
            await waitFor(() => expect(screen.queryByTestId('drawer-content')).toBeNull());
        } finally {
            motionPreference.reduced = false;
        }
    });

    it('does not dismiss the parent while a nested drawer is exiting', async () => {
        const parentChange = vi.fn();
        const renderTree = (childOpen: boolean) => (
            <RightDrawer open onOpenChange={parentChange}>
                parent body
                <RightDrawer open={childOpen} onOpenChange={() => undefined}>child body</RightDrawer>
            </RightDrawer>
        );
        const { rerender } = render(renderTree(true));
        rerender(renderTree(false));
        expect(screen.getByText('child body')).toBeTruthy();
        fireEvent.click(screen.getAllByTestId('drawer-dismiss')[0]);
        expect(parentChange).not.toHaveBeenCalled();
        await waitFor(() => expect(screen.queryByText('child body')).toBeNull());
        expect(screen.getByText('parent body')).toBeTruthy();
    });

    it.each([false, true])('keeps floating margins below the titlebar (desktop=%s)', (desktop) => {
        Object.defineProperty(window, 'aicpDesktop', {
            configurable: true,
            value: { isDesktop: desktop },
        });

        render(
            <RightDrawer open onOpenChange={() => undefined}>
                <div>desktop drawer</div>
            </RightDrawer>,
        );

        const overlay = screen.getByTestId('drawer-overlay');
        const content = screen.getByTestId('drawer-content');
        const titlebar = desktop ? 36 : 0;
        expect(overlay.style.top).toBe(`${titlebar}px`);
        expect(overlay.style.height).toBe(`calc(100dvh - ${titlebar}px)`);
        expect(content.style.top).toBe(`${titlebar + 10}px`);
        expect(content.style.height).toBe(`calc(100dvh - ${titlebar + 20}px)`);
        expect(content.style.maxHeight).toBe(content.style.height);
        expect(content.style.right).toBe('10px');
    });
});

it('exposes the actual desktop titlebar inset to floating drawer styles', () => {
    const original = Object.getOwnPropertyDescriptor(window, 'aicpDesktop');
    Object.defineProperty(window, 'aicpDesktop', { configurable: true, value: { isDesktop: true } });
    try {
        render(<RightDrawer open onOpenChange={() => undefined}><div>desktop</div></RightDrawer>);
        expect(screen.getByTestId('drawer-content').style.getPropertyValue('--right-drawer-top-offset')).toBe('36px');
    } finally {
        if (original) Object.defineProperty(window, 'aicpDesktop', original);
        else Reflect.deleteProperty(window, 'aicpDesktop');
    }
});

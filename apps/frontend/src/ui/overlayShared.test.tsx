import { describe, expect, it } from 'vitest';
import { useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import {
    applyDisabledToChild,
    createOverlayContext,
    isDisabledProp,
    renderOverlayClose,
    renderOverlayTrigger,
    useOverlayOpenState,
    type OverlayOpenState,
} from './overlayShared';

describe('isDisabledProp', () => {
    it('detects disabled / aria-disabled / data-disabled', () => {
        expect(isDisabledProp(undefined)).toBe(false);
        expect(isDisabledProp({})).toBe(false);
        expect(isDisabledProp({ disabled: true })).toBe(true);
        expect(isDisabledProp({ 'aria-disabled': true })).toBe(true);
        expect(isDisabledProp({ 'aria-disabled': 'true' })).toBe(true);
        expect(isDisabledProp({ 'aria-disabled': 'false' })).toBe(false);
        expect(isDisabledProp({ 'data-disabled': true })).toBe(true);
        expect(isDisabledProp({ 'data-disabled': '' })).toBe(true);
        expect(isDisabledProp({ 'data-disabled': 'true' })).toBe(true);
        expect(isDisabledProp({ 'data-disabled': 'false' })).toBe(false);
    });
});

function OpenStateProbe(props: {
    open?: boolean;
    defaultOpen?: boolean;
    disabled?: boolean;
    onOpenChange?: (open: boolean) => void;
}) {
    const state = useOverlayOpenState(props);
    return (
        <div>
            <span data-testid="open">{String(state.open)}</span>
            <span data-testid="disabled">{String(state.disabled)}</span>
            <button type="button" data-testid="open-btn" onClick={() => state.onOpen()}>
                open
            </button>
            <button type="button" data-testid="close-btn" onClick={() => state.onClose()}>
                close
            </button>
            <button type="button" data-testid="set-true" onClick={() => state.setOpen(true)}>
                set true
            </button>
        </div>
    );
}

describe('useOverlayOpenState', () => {
    it('uncontrolled toggles open/close', () => {
        render(<OpenStateProbe defaultOpen={false} />);
        expect(screen.getByTestId('open').textContent).toBe('false');
        fireEvent.click(screen.getByTestId('open-btn'));
        expect(screen.getByTestId('open').textContent).toBe('true');
        fireEvent.click(screen.getByTestId('close-btn'));
        expect(screen.getByTestId('open').textContent).toBe('false');
    });

    it('controlled mode relies on open prop', () => {
        function Controlled() {
            const [open, setOpen] = useState(false);
            return <OpenStateProbe open={open} onOpenChange={setOpen} />;
        }
        render(<Controlled />);
        expect(screen.getByTestId('open').textContent).toBe('false');
        fireEvent.click(screen.getByTestId('open-btn'));
        expect(screen.getByTestId('open').textContent).toBe('true');
    });

    it('blocks opening when root disabled but allows close', () => {
        const changes: boolean[] = [];
        render(
            <OpenStateProbe
                defaultOpen
                disabled
                onOpenChange={(next) => changes.push(next)}
            />,
        );
        expect(screen.getByTestId('open').textContent).toBe('true');
        fireEvent.click(screen.getByTestId('set-true'));
        expect(screen.getByTestId('open').textContent).toBe('true');
        expect(changes).toEqual([]);

        fireEvent.click(screen.getByTestId('close-btn'));
        expect(screen.getByTestId('open').textContent).toBe('false');
        expect(changes).toEqual([false]);
    });
});

describe('createOverlayContext', () => {
    it('throws outside provider and works inside', () => {
        const { Ctx, useOverlayContext } = createOverlayContext('Demo');

        function Consumer() {
            const ctx = useOverlayContext('Demo.Child');
            return <span data-testid="ctx-open">{String(ctx.open)}</span>;
        }

        expect(() => render(<Consumer />)).toThrow(/Demo\.Child must be used within <Demo>/);

        const state: OverlayOpenState = {
            open: true,
            setOpen: () => undefined,
            onOpen: () => undefined,
            onClose: () => undefined,
            disabled: false,
        };
        render(
            <Ctx.Provider value={state}>
                <Consumer />
            </Ctx.Provider>,
        );
        expect(screen.getByTestId('ctx-open').textContent).toBe('true');
    });
});

function TriggerHarness({
    rootDisabled = false,
    triggerDisabled = false,
    childDisabled = false,
    asChild = true,
}: {
    rootDisabled?: boolean;
    triggerDisabled?: boolean;
    childDisabled?: boolean;
    asChild?: boolean;
}) {
    const state = useOverlayOpenState({ disabled: rootDisabled });
    return (
        <div>
            <span data-testid="open">{String(state.open)}</span>
            {renderOverlayTrigger(
                'Demo.Trigger',
                {
                    asChild,
                    disabled: triggerDisabled,
                    children: asChild ? (
                        <button
                            type="button"
                            data-testid="trigger"
                            disabled={childDisabled || undefined}
                        >
                            open
                        </button>
                    ) : (
                        <span data-testid="trigger-label">open</span>
                    ),
                },
                state,
            )}
            {renderOverlayClose(
                'Demo.Close',
                {
                    asChild: true,
                    children: (
                        <button type="button" data-testid="close">
                            close
                        </button>
                    ),
                },
                state,
            )}
        </div>
    );
}

describe('renderOverlayTrigger / Close / applyDisabledToChild', () => {
    it('opens on click and Close closes', () => {
        render(<TriggerHarness />);
        fireEvent.click(screen.getByTestId('trigger'));
        expect(screen.getByTestId('open').textContent).toBe('true');
        fireEvent.click(screen.getByTestId('close'));
        expect(screen.getByTestId('open').textContent).toBe('false');
    });

    it('does not open when disabled', () => {
        render(<TriggerHarness rootDisabled />);
        fireEvent.click(screen.getByTestId('trigger'));
        expect(screen.getByTestId('open').textContent).toBe('false');
    });

    it('stops open when child onClick preventDefault', () => {
        function Case() {
            const state = useOverlayOpenState({});
            return (
                <div>
                    <span data-testid="open">{String(state.open)}</span>
                    {renderOverlayTrigger(
                        'Demo.Trigger',
                        {
                            children: (
                                <button
                                    type="button"
                                    data-testid="trigger"
                                    onClick={(e) => e.preventDefault()}
                                >
                                    open
                                </button>
                            ),
                        },
                        state,
                    )}
                </div>
            );
        }
        render(<Case />);
        fireEvent.click(screen.getByTestId('trigger'));
        expect(screen.getByTestId('open').textContent).toBe('false');
    });

    it('asChild=false wraps non-button child', () => {
        render(<TriggerHarness asChild={false} />);
        fireEvent.click(screen.getByTestId('trigger-label'));
        expect(screen.getByTestId('open').textContent).toBe('true');
    });

    it('applyDisabledToChild returns original when not disabled', () => {
        const child = <button type="button">ok</button>;
        const result = applyDisabledToChild('X', { children: child }, false);
        expect(result).toBe(child);
    });

    it('applyDisabledToChild marks child disabled when root disabled', () => {
        const result = applyDisabledToChild(
            'X',
            { children: <button type="button" data-testid="btn">ok</button> },
            true,
        );
        render(<div>{result}</div>);
        const btn = screen.getByTestId('btn') as HTMLButtonElement;
        expect(btn.disabled).toBe(true);
        expect(btn.getAttribute('aria-disabled')).toBe('true');
    });
});

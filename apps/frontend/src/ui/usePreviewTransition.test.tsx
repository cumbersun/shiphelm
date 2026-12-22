import { act, renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { usePreviewTransition } from './usePreviewTransition';

const preference = vi.hoisted(() => ({ reduced: false }));
vi.mock('framer-motion', () => ({ useReducedMotion: () => preference.reduced }));

it('keeps caller content mounted until exit completes and closes only once', () => {
    const close = vi.fn();
    const { result } = renderHook(() => usePreviewTransition(true, close, 'a'));
    expect(result.current.opened).toBe(true);
    act(() => { result.current.close(); result.current.close(); });
    expect(result.current.opened).toBe(false);
    expect(close).not.toHaveBeenCalled();
    act(() => result.current.transitionProps.onExited());
    expect(close).toHaveBeenCalledTimes(1);
    act(() => result.current.transitionProps.onExited());
    expect(close).toHaveBeenCalledTimes(1);
});

it('a new document cancels a pending close so its content is not dismissed', () => {
    const close = vi.fn();
    const { result, rerender } = renderHook(({ id }) => usePreviewTransition(true, close, id), { initialProps: { id: 'a' } });
    act(() => result.current.close());
    rerender({ id: 'b' });
    act(() => result.current.transitionProps.onExited());
    expect(result.current.opened).toBe(true);
    expect(close).not.toHaveBeenCalled();
});

it('restores keyboard focus to the trigger after exit', () => {
    const button = document.createElement('button');
    document.body.append(button);
    button.focus();
    const { result } = renderHook(() => usePreviewTransition(true, vi.fn(), 'a'));
    button.blur();
    act(() => result.current.close());
    act(() => result.current.transitionProps.onExited());
    expect(document.activeElement).toBe(button);
    button.remove();
});

it('reduced motion removes spatial movement and transition waiting', () => {
    preference.reduced = true;
    const { result } = renderHook(() => usePreviewTransition(true, vi.fn(), 'a'));
    expect(result.current.transitionProps.duration).toBe(0);
    expect(result.current.transitionProps.exitDuration).toBe(0);
    expect(result.current.transitionProps.transition.out.transform).toBe('none');
    preference.reduced = false;
});

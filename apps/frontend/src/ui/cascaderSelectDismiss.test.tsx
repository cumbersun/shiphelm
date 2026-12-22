import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { CascaderSelect } from './CascaderSelect';

// Behavioral replacement for source-text assertions of the same dismissal contract.
const options = [{ value: 'root', label: '业务线', children: [{ value: 'leaf', label: '模块' }] }];
it('keeps inside clicks and IME Escape local, dismisses on ordinary Escape or outside pointer', () => {
    const changed = vi.fn();
    render(<CascaderSelect options={options} onChange={changed} data-testid="dismiss" />);
    const trigger = screen.getByTestId('dismiss-trigger');
    fireEvent.click(trigger);
    fireEvent.pointerDown(screen.getByTestId('dismiss-panel'));
    fireEvent.keyDown(document, { key: 'Escape', isComposing: true });
    expect(screen.getByTestId('dismiss-panel')).toBeTruthy();
    const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    fireEvent(document, escape);
    expect(escape.defaultPrevented).toBe(true);
    expect(screen.queryByTestId('dismiss-panel')).toBeNull();
    fireEvent.click(trigger);
    fireEvent.pointerDown(document.body);
    expect(screen.queryByTestId('dismiss-panel')).toBeNull();
    expect(changed).not.toHaveBeenCalled();
});
it('toggles closed on the same trigger and removes Escape interception when unmounted', () => {
    const view = render(<CascaderSelect options={options} data-testid="toggle-dismiss" />);
    const trigger = screen.getByTestId('toggle-dismiss-trigger');
    fireEvent.click(trigger);
    expect(screen.getByTestId('toggle-dismiss-panel')).toBeTruthy();
    fireEvent.click(trigger);
    expect(screen.queryByTestId('toggle-dismiss-panel')).toBeNull();
    fireEvent.click(trigger);
    view.unmount();
    const escape = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
    fireEvent(document, escape);
    expect(escape.defaultPrevented).toBe(false);
});

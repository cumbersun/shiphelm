import { afterEach, expect, test } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { executionWidths, PanelResizeHandle } from './ExecutionLayout';
import { addedFilePatch } from './GitChanges';

afterEach(cleanup);
test('sidebars preserve at least 420px of chat and hide history before squeezing chat', () => {
    for (const available of [240, 320, 600, 720, 800, 900, 1200, 1600]) {
        for (const resourcesOpen of [false, true]) {
            for (const preferred of [undefined, 0, 300, 2000]) {
                const layout = executionWidths(available, true, resourcesOpen, preferred, preferred);
                const chat = available - (layout.leftVisible ? layout.history : 0) - (resourcesOpen && !layout.compact ? layout.resources : 0);
                expect(chat).toBeGreaterThanOrEqual(Math.min(420, available));
            }
        }
    }
    expect(executionWidths(800, true, true).leftVisible).toBe(false);
    expect(executionWidths(1200, true, true).leftVisible).toBe(true);
    expect(executionWidths(1600, true, true).resources).toBe(640);
    expect(executionWidths(600, true, true).compact).toBe(true);
});
test('resize controls support directional keyboard resizing, limits and reset', () => {
    function Harness() {
        const [width, setWidth] = useState<number>();
        return <PanelResizeHandle label="资源" edge="start" width={width ?? 640} min={280} max={1000} onChange={setWidth} />;
    }
    render(<Harness />);
    const handle = screen.getByRole('separator');
    fireEvent.keyDown(handle, { key: 'ArrowLeft' }); expect(handle.getAttribute('aria-valuenow')).toBe('656');
    fireEvent.keyDown(handle, { key: 'End' }); expect(handle.getAttribute('aria-valuenow')).toBe('1000');
    fireEvent.keyDown(handle, { key: 'ArrowLeft' }); expect(handle.getAttribute('aria-valuenow')).toBe('1000');
    fireEvent.doubleClick(handle); expect(handle.getAttribute('aria-valuenow')).toBe('640');
});
test('new files are additions without a phantom trailing line', () => {
    expect(addedFilePatch('one\ntwo\n')).toBe('+one\n+two');
    expect(addedFilePatch('')).toBe('');
    expect(addedFilePatch('\n')).toBe('+');
});

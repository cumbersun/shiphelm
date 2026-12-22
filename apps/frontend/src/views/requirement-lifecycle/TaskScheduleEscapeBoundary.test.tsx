import { useRef, useState, useLayoutEffect } from 'react';
import { createPortal } from 'react-dom';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { TaskScheduleEscapeBoundary } from './TaskScheduleEscapeBoundary';

afterEach(cleanup);

it.each([false, true])('Escape closes only the date editor and restores its trigger (portal=%s)', (portal) => {
    const closeDetail = vi.fn();
    const commit = vi.fn();
    function Editor() {
        const [open, setOpen] = useState(false);
        const trigger = useRef<HTMLButtonElement>(null);
        const restore = useRef(false);
        useLayoutEffect(() => {
            if (!open && restore.current) trigger.current?.focus();
        }, [open]);
        const input = <input aria-label="开始" onChange={commit} />;
        return <div onKeyDown={(event) => { if (event.key === 'Escape') closeDetail(); }}>
            {open ? <TaskScheduleEscapeBoundary open onEscape={() => { restore.current = true; setOpen(false); }}>
                {portal ? createPortal(input, document.body) : input}
            </TaskScheduleEscapeBoundary> : <button ref={trigger} onClick={() => setOpen(true)}>排期</button>}
        </div>;
    }
    render(<Editor />);
    fireEvent.click(screen.getByRole('button', { name: '排期' }));
    fireEvent.keyDown(screen.getByLabelText('开始'), { key: 'Escape', isComposing: true });
    expect(screen.getByLabelText('开始')).toBeTruthy();
    closeDetail.mockClear();
    fireEvent.keyDown(screen.getByLabelText('开始'), { key: 'Escape' });
    expect(screen.queryByLabelText('开始')).toBeNull();
    expect(closeDetail).not.toHaveBeenCalled();
    expect(commit).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '排期' }));
});

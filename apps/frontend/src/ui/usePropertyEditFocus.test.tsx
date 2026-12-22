import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { usePropertyEditFocus } from './usePropertyEditFocus';

function Field() {
    const [opened, setOpened] = useState(false);
    const triggerRef = usePropertyEditFocus(opened);
    return <><button onClick={() => setOpened(false)}>外部</button>{opened
        ? <input aria-label="编辑" autoFocus onKeyDown={event => { if (event.key === 'Escape') setOpened(false); }} />
        : <button ref={triggerRef} onClick={() => setOpened(true)}>属性</button>}</>;
}

it('鼠标点击外部收起后不将焦点送回触发器', async () => {
    render(<Field />);
    fireEvent.click(screen.getByRole('button', { name: '属性' }));
    fireEvent.pointerDown(screen.getByRole('button', { name: '外部' }));
    fireEvent.click(screen.getByRole('button', { name: '外部' }));
    await new Promise(resolve => requestAnimationFrame(resolve));
    expect(document.activeElement).not.toBe(screen.getByRole('button', { name: '属性' }));
});

it('Esc退出后仍可回到属性触发器继续键盘操作', async () => {
    render(<Field />);
    fireEvent.click(screen.getByRole('button', { name: '属性' }));
    fireEvent.pointerDown(screen.getByLabelText('编辑'));
    fireEvent.keyDown(screen.getByLabelText('编辑'), { key: 'Escape' });
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '属性' })));
});

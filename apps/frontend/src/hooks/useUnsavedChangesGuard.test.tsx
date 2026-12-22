import { useState } from 'react';
import { BrowserRouter, Link, Route, Routes, useNavigate } from 'react-router-dom';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { useUnsavedChangesGuard } from './useUnsavedChangesGuard';

function Editor() {
    const [draft, setDraft] = useState('');
    const guard = useUnsavedChangesGuard(Boolean(draft));
    const navigate = useNavigate();
    return <><input aria-label="草稿" value={draft} onChange={e => setDraft(e.target.value)} />
        <Link to="/other">离开</Link><Link to="?item=1">详情抽屉</Link>
        <button onClick={() => { guard.allowNextNavigation(); navigate('/saved'); }}>另存成功</button>
        {guard.open && <div role="dialog"><button onClick={guard.cancel}>继续编辑</button><button onClick={guard.discard}>放弃</button></div>}
    </>;
}
function Harness() { return <BrowserRouter><Routes><Route path="/edit" element={<Editor />} /><Route path="*" element={<span>已离开</span>} /></Routes></BrowserRouter>; }
beforeEach(() => { window.history.replaceState({ idx: 0 }, '', '/edit'); });
it('blocks route changes, keeps a cancelled draft, and permits explicit discard', () => {
    render(<Harness />);
    fireEvent.change(screen.getByLabelText('草稿'), { target: { value: '保留' } });
    fireEvent.click(screen.getByText('离开'));
    expect(window.location.pathname).toBe('/edit');
    fireEvent.click(screen.getByText('继续编辑'));
    expect(screen.getByLabelText('草稿')).toHaveProperty('value', '保留');
    fireEvent.click(screen.getByText('详情抽屉'));
    expect(window.location.search).toBe('?item=1');
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByText('离开'));
    fireEvent.click(screen.getByText('放弃'));
    expect(window.location.pathname).toBe('/other');
});
it('protects reload and bypasses only a successful save-as navigation', () => {
    render(<Harness />);
    fireEvent.change(screen.getByLabelText('草稿'), { target: { value: '保留' } });
    const event = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    fireEvent.click(screen.getByText('另存成功'));
    expect(window.location.pathname).toBe('/saved');
});
it('restores browser Back before asking and replays it only after discard', async () => {
    window.history.replaceState({ idx: 0 }, '', '/other');
    window.history.pushState({ idx: 1 }, '', '/edit');
    render(<Harness />);
    fireEvent.change(screen.getByLabelText('草稿'), { target: { value: '返回仍保留' } });
    await act(async () => { window.history.back(); });
    await screen.findByRole('dialog');
    await waitFor(() => expect(window.location.pathname).toBe('/edit'));
    fireEvent.click(screen.getByText('继续编辑'));
    expect(screen.getByLabelText('草稿')).toHaveProperty('value', '返回仍保留');
    await act(async () => { window.history.back(); });
    await screen.findByRole('dialog');
    fireEvent.click(screen.getByText('放弃'));
    await screen.findByText('已离开');
    expect(window.location.pathname).toBe('/other');
});

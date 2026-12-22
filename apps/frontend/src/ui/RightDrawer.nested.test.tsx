import { expect, it, vi } from 'vitest';
import { useState } from 'react';
import { createPortal } from 'react-dom';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { PhotoProvider, PhotoView } from 'react-photo-view';
import { RightDrawer } from './RightDrawer';

vi.unmock('@gate/popover');

async function nextFrame() {
    await act(async () => { await new Promise((resolve) => requestAnimationFrame(resolve)); });
}

function NestedScenario({ create = false, portal = false }: { create?: boolean; portal?: boolean }) {
    const [open, setOpen] = useState(true);
    const [childOpen, setChildOpen] = useState(true);
    return <>
        <button>outside all drawers</button>
        <RightDrawer open={open} onOpenChange={setOpen}>
            <p>requirement body</p>
            {portal ? childOpen && createPortal(
                <button onClick={() => setChildOpen(false)} onKeyDown={(e) => {
                    if (e.key === 'Escape') setChildOpen(false);
                }}>portal action</button>, document.body,
            ) : <RightDrawer open={childOpen} onOpenChange={setChildOpen}
                closeOnClickOutside={!create} closeOnEscape={!create} zIndex={1002}>
                {({ close }) => <><input aria-label="bug title" /><button onClick={close}>close bug</button></>}
            </RightDrawer>}
        </RightDrawer>
    </>;
}

it('closing the nested create-Bug drawer preserves its requirement', async () => {
    render(<NestedScenario create />);
    fireEvent.click(screen.getByText('close bug'));
    await nextFrame();
    await waitFor(() => expect(screen.queryByLabelText('bug title')).toBeNull());
    expect(screen.queryByText('requirement body')).not.toBeNull();
});

it('Escape inside the create-Bug form preserves both drawers', async () => {
    render(<NestedScenario create />);
    fireEvent.keyDown(screen.getByLabelText('bug title'), { key: 'Escape' });
    await nextFrame();
    expect(screen.queryByLabelText('bug title')).not.toBeNull();
    expect(screen.queryByText('requirement body')).not.toBeNull();
});

it('Escape in a nested Bug detail closes only that detail', async () => {
    render(<NestedScenario />);
    fireEvent.keyDown(screen.getByLabelText('bug title'), { key: 'Escape' });
    await nextFrame();
    await waitFor(() => expect(screen.queryByLabelText('bug title')).toBeNull());
    expect(screen.queryByText('requirement body')).not.toBeNull();
});

it.each(['click', 'Escape'])('closing a child portal via %s preserves the requirement', async (action) => {
    render(<NestedScenario portal />);
    const target = screen.getByText('portal action');
    if (action === 'click') fireEvent.click(target);
    else fireEvent.keyDown(target, { key: 'Escape' });
    await nextFrame();
    expect(screen.queryByText('portal action')).toBeNull();
    expect(screen.queryByText('requirement body')).not.toBeNull();
});

it('clicking outside a nested create-Bug form preserves both drawers', async () => {
    render(<NestedScenario create />);
    fireEvent.click(screen.getByText('outside all drawers'));
    await nextFrame();
    expect(screen.queryByLabelText('bug title')).not.toBeNull();
    expect(screen.queryByText('requirement body')).not.toBeNull();
});

it.each(['click', 'Escape'])('closing a comment photo via %s preserves the requirement', async (action) => {
    function CommentScenario() {
        const [open, setOpen] = useState(true);
        return <RightDrawer open={open} onOpenChange={setOpen}>
            <p>requirement body</p>
            <PhotoProvider speed={() => 0}>
                <PhotoView src="/example.png"><button>comment photo</button></PhotoView>
            </PhotoProvider>
        </RightDrawer>;
    }
    render(<CommentScenario />);
    fireEvent.click(screen.getByText('comment photo'));
    await nextFrame();
    expect(document.querySelector('.PhotoView-Portal')).not.toBeNull();
    if (action === 'Escape') fireEvent.keyDown(document, { key: 'Escape' });
    else fireEvent.click(document.querySelector('.PhotoView-Slider__toolbarIcon')!);
    await nextFrame();
    expect(document.querySelector('.PhotoView-Portal:not(.PhotoView-Slider__willClose)')).toBeNull();
    expect(screen.queryByText('requirement body')).not.toBeNull();
});

it('a successful async create closes only the Bug form and restores normal parent dismissal', async () => {
    const saveBug = vi.fn().mockResolvedValue({ id: 'bug-created' });
    function CreateScenario() {
        const [open, setOpen] = useState(true);
        const [creating, setCreating] = useState(true);
        return <>
            <button>outside all drawers</button>
            <RightDrawer open={open} onOpenChange={setOpen}>
                <p>requirement body</p>
                <RightDrawer open={creating} onOpenChange={setCreating} closeOnClickOutside={false} closeOnEscape={false}>
                    {({ close }) => <button onClick={async () => { await saveBug(); close(); }}>create Bug</button>}
                </RightDrawer>
            </RightDrawer>
        </>;
    }
    render(<CreateScenario />);
    fireEvent.click(screen.getByText('create Bug'));
    await nextFrame();
    expect(saveBug).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByText('create Bug')).toBeNull());
    expect(screen.queryByText('requirement body')).not.toBeNull();
    fireEvent.click(screen.getByText('outside all drawers'));
    await nextFrame();
    await waitFor(() => expect(screen.queryByText('requirement body')).toBeNull());
});

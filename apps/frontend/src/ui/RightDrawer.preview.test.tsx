import { afterEach, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { RightDrawer } from './RightDrawer';
import { closePreviewModal, openPreviewModal, usePreviewModalStore } from '@/components/GlobalPreviewModal/store';

// Exercise the real drawer's document listeners and deferred outside-click check.
vi.unmock('@gate/popover');

function PreviewScenario() {
    const [open, setOpen] = useState(true);
    const previewOpen = usePreviewModalStore((state) => state.open);
    return <>
        <button onClick={() => undefined}>outside drawer</button>
        <RightDrawer open={open} onOpenChange={setOpen}>
            <p>drawer body</p>
        </RightDrawer>
        {previewOpen && <button
            onClick={closePreviewModal}
            onKeyDown={(event) => { if (event.key === 'Escape') closePreviewModal(); }}
        >close image preview</button>}
    </>;
}

async function nextFrame() {
    await act(async () => { await new Promise((resolve) => requestAnimationFrame(resolve)); });
}

afterEach(() => closePreviewModal());

it.each(['click', 'Escape'])('closing global image preview via %s preserves the drawer', async (action) => {
    render(<PreviewScenario />);
    act(() => openPreviewModal({ url: '/example.png', kind: 'image' }));
    const preview = screen.getByText('close image preview');
    if (action === 'click') fireEvent.click(preview);
    else fireEvent.keyDown(preview, { key: 'Escape' });
    await nextFrame();
    expect(screen.queryByText('close image preview')).toBeNull();
    expect(screen.queryByText('drawer body')).not.toBeNull();

    fireEvent.click(screen.getByText('outside drawer'));
    await nextFrame();
    // Logical close starts an exit; removal follows the 180ms animation.
    await waitFor(() => expect(screen.queryByText('drawer body')).toBeNull());
});

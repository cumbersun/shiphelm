import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { useState, type ReactNode } from 'react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { RequirementDetailPreviewDrawer } from '../../requirement-lifecycle/RequirementDetailPreviewDrawer';
vi.mock('@/ui', () => ({ RightDrawer: ({ children, open }: { children: ReactNode; open: boolean }) => open ? children : null }));
vi.mock('@/components/WindowTopBar', () => ({ WINDOW_TOP_BAR_HEIGHT: 36, isDesktopClient: () => false }));
vi.mock('../../requirement-lifecycle/BoardPageV5', () => ({ BoardPageV5: ({ fullscreen, onToggleFullscreen, onClosePreview }: {
    fullscreen: boolean; onToggleFullscreen: () => void; onClosePreview: () => void;
}) => <><output aria-label="size">{String(fullscreen)}</output><button onClick={onToggleFullscreen}>resize child</button><button onClick={onClosePreview}>close child</button></> }));
function Scenario() {
    const [open, setOpen] = useState(true);
    return <><RequirementDetailPreviewDrawer open={open} requirementId="child" onOpenChange={setOpen} syncFullscreenWithUrl={false} />
        <output aria-label="host URL">{useLocation().search}</output></>;
}
it('associated requirement resize and close preserve the host full-screen requirement and BUG', () => {
    const host = '?requirementId=parent&requirementFullscreen=1&bugId=bug';
    render(<MemoryRouter initialEntries={[`/${host}`]}><Scenario /></MemoryRouter>);
    expect(screen.getByLabelText('size').textContent).toBe('false');
    fireEvent.click(screen.getByText('resize child'));
    expect(screen.getByLabelText('size').textContent).toBe('true');
    fireEvent.click(screen.getByText('close child'));
    expect(screen.getByLabelText('host URL').textContent).toBe(host);
});

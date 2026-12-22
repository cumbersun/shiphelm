import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import type { ReactNode } from 'react';
import { BugDetailPreviewDrawer } from './BugDetailPreviewDrawer';

vi.mock('@/ui', () => ({ RightDrawer: ({ children, width, dataNodeId, animateResize, onOpenChange }: {
    children: (args: { close: () => void }) => ReactNode;
    width: string; dataNodeId: string; animateResize: boolean; onOpenChange: (open: boolean) => void;
}) => <div data-testid="drawer" data-width={width} data-node-id={dataNodeId} data-resize={animateResize}>
    {children({ close: () => onOpenChange(false) })}
</div> }));
vi.mock('@/components/WindowTopBar', () => ({ WINDOW_TOP_BAR_HEIGHT: 36, isDesktopClient: () => false }));
vi.mock('./ProjectSpaceBugDetailPage', () => ({ ProjectSpaceBugDetailPage: ({ onToggleFullscreen, onClosePreview }: {
    onToggleFullscreen: () => void; onClosePreview: () => void;
}) => <><button onClick={onToggleFullscreen}>toggle size</button><button onClick={onClosePreview}>close bug</button></> }));
function Location() { return <output>{useLocation().search}</output>; }

it('keeps fullscreen inside the viewport and preserves host URL state when resizing', () => {
    const close = vi.fn();
    render(<MemoryRouter initialEntries={['/?requirementId=parent&viewId=mine']}>
        <BugDetailPreviewDrawer open bugId="bug" onOpenChange={close} /><Location />
    </MemoryRouter>);
    fireEvent.click(screen.getByText('toggle size'));
    expect(screen.getByTestId('drawer').getAttribute('data-width')).toBe('calc(100vw - 20px)');
    expect(screen.getByTestId('drawer').getAttribute('data-resize')).toBe('true');
    expect(screen.getByRole('status').textContent).toContain('requirementId=parent');
    fireEvent.click(screen.getByText('close bug'));
    expect(close).toHaveBeenCalledWith(false);
});
it('uses an independent style scope from requirement details', () => {
    render(<MemoryRouter><BugDetailPreviewDrawer open bugId="bug" onOpenChange={vi.fn()} /></MemoryRouter>);
    expect(screen.getByTestId('drawer').getAttribute('data-node-id')).not.toBe('1221:131064');
});

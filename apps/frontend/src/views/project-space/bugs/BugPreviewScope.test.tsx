import { expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { BugPreviewScope, useRequirementBugPreview } from './BugPreviewScope';

function Preview() {
    const { bugId, setBugId, syncQuery } = useRequirementBugPreview();
    return <>
        <output aria-label="current bug">{bugId ?? 'closed'}</output>
        <output aria-label="URL">{useLocation().search}</output>
        <button onClick={() => { setBugId('child'); syncQuery('child'); }}>open</button>
        <button onClick={() => { setBugId(null); syncQuery(null); }}>close</button>
    </>;
}
it('nested associated requirements do not reopen the host BUG or overwrite its URL', () => {
    render(<MemoryRouter initialEntries={['/?bugId=host&requirementId=parent']}>
        <BugPreviewScope.Provider value={1004}><Preview /></BugPreviewScope.Provider>
    </MemoryRouter>);
    expect(screen.getByLabelText('current bug').textContent).toBe('closed');
    fireEvent.click(screen.getByText('open'));
    expect(screen.getByLabelText('current bug').textContent).toBe('child');
    fireEvent.click(screen.getByText('close'));
    expect(screen.getByLabelText('current bug').textContent).toBe('closed');
    expect(screen.getByLabelText('URL').textContent).toBe('?bugId=host&requirementId=parent');
});
it('normal requirement pages retain BUG deep links and preserve their parent on close', () => {
    render(<MemoryRouter initialEntries={['/?bugId=host&requirementId=parent']}><Preview /></MemoryRouter>);
    expect(screen.getByLabelText('current bug').textContent).toBe('host');
    fireEvent.click(screen.getByText('close'));
    expect(screen.getByLabelText('URL').textContent).toBe('?requirementId=parent');
});

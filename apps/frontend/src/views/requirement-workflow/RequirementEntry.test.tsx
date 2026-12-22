import { afterEach, expect, test } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { RequirementEntry, REQUIREMENT_ENTRY_PATH, resolveRequirementEntry } from './RequirementEntry';

afterEach(cleanup);
test('resolves requirement-only and workflow targets through the existing page routes', () => {
    expect(resolveRequirementEntry(new URLSearchParams('requirementId=req'))).toBe('/project-space/requirements/req');
    expect(resolveRequirementEntry(new URLSearchParams('requirementId=req&workItemId=work&stepId=step&instanceId=instance')))
        .toBe('/project-space/requirements/req/work-items/work?task_tab=workflow&workflow_step=step&workflow_instance=instance');
});
test.each(['', 'workItemId=work', 'requirementId=req&stepId=step', 'requirementId=../bad', 'requirementId=a&requirementId=b'])('rejects incomplete or ambiguous links: %s', query => {
    expect(resolveRequirementEntry(new URLSearchParams(query))).toBeNull();
});
test('replaces entry in history without rendering an intermediate page or forwarding redirect URLs', async () => {
    const router = createMemoryRouter([
        { path: '/previous', element: <div>上一页</div> },
        { path: REQUIREMENT_ENTRY_PATH, element: <RequirementEntry /> },
        { path: '/project-space/requirements/:id/work-items/:workItemId', element: <button onClick={() => void router.navigate(-1)}>返回</button> },
    ], { initialEntries: ['/previous', '/open/requirement?requirementId=req&workItemId=work&stepId=step&redirect=https://evil.example'], initialIndex: 1 });
    render(<RouterProvider router={router} />);
    await screen.findByRole('button', { name: '返回' });
    expect(router.state.location.pathname).toBe('/project-space/requirements/req/work-items/work');
    expect(router.state.location.search).not.toContain('evil');
    expect(screen.queryByRole('alert')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '返回' }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/previous'));
});
test('invalid entry displays a clear error instead of redirecting', async () => {
    const router = createMemoryRouter([{ path: REQUIREMENT_ENTRY_PATH, element: <RequirementEntry /> }], { initialEntries: ['/open/requirement'] });
    render(<RouterProvider router={router} />);
    expect((await screen.findByRole('alert')).textContent).toContain('链接不完整或无效');
});

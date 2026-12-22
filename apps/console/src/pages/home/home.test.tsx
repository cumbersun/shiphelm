import { expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import ConsoleEntry from './index';

vi.mock('@/app/session', () => ({ useSession: () => ({ me: { role: 'admin', moduleKeys: [] } }) }));
it('opens the first available module from the console entry', async () => {
    render(<MemoryRouter><Routes>
        <Route index element={<ConsoleEntry />} />
        <Route path="/announcements" element={<h1>通知公告</h1>} />
    </Routes></MemoryRouter>);
    expect(await screen.findByRole('heading', { name: '通知公告' })).toBeTruthy();
});

import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { LoginPage } from './LoginPage';

const fetchMe = vi.hoisted(() => vi.fn());
vi.mock('@/api/user', () => ({
    fetchMe,
    fetchAuthProviders: vi.fn(),
    buildGitHubLoginUrl: vi.fn(() => null),
    loginLocal: vi.fn(),
}));

beforeEach(() => {
    fetchMe.mockReset();
});

it('shows the login recovery card as plain text', async () => {
    fetchMe.mockRejectedValue(Object.assign(new Error('登录状态恢复失败，请重试'), { status: 500 }));
    render(<MemoryRouter><LoginPage /></MemoryRouter>);
    expect(await screen.findByRole('heading', { name: '登录状态异常' })).toBeTruthy();
    expect(screen.getByText('未能自动恢复登录状态')).toBeTruthy();
    expect(screen.getByRole('button', { name: '重试' })).toBeTruthy();
});

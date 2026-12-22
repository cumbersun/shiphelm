import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AgentMessageText } from './AgentMessageText';

it('asks before opening an external link from an agent message', () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    render(<MemoryRouter><AgentMessageText text="[外部文档](https://example.com/doc)" /></MemoryRouter>);
    fireEvent.click(screen.getByRole('link', { name: '外部文档' }));
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(screen.getByText('https://example.com/doc')).toBeTruthy();
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '继续访问' }));
    expect(open).toHaveBeenCalledWith('https://example.com/doc', '_blank', 'noreferrer');
    expect(screen.queryByRole('dialog')).toBeNull();
    open.mockRestore();
});

it('keeps the external page closed when the confirmation is cancelled', () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    render(<MemoryRouter><AgentMessageText text="[外部文档](https://example.com/doc)" /></MemoryRouter>);
    fireEvent.click(screen.getByRole('link', { name: '外部文档' }));
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(open).not.toHaveBeenCalled();
    expect(screen.queryByRole('dialog')).toBeNull();
    open.mockRestore();
});

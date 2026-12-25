import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { NimbusApplicationsLinkButton } from './NimbusApplicationsLinkButton';

vi.mock('@gate/gate-ui', () => ({ showNotification: vi.fn() }));

afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

it('opens the Nimbus applications list in a new tab without tokens', () => {
    vi.stubEnv('VITE_NIMBUS_APPLICATIONS_URL', 'https://nimbus.example.com/applications');
    const open = vi.fn(() => null);
    vi.stubGlobal('open', open);
    render(<NimbusApplicationsLinkButton />);
    const button = screen.getByRole('button', { name: '前往云枢应用管理' });
    expect(button.querySelector('svg[data-nimbus-icon="true"]')).not.toBeNull();
    expect(button.querySelector('img')).toBeNull();
    fireEvent.click(button);
    expect(open).toHaveBeenCalledTimes(1);
    expect(open).toHaveBeenCalledWith(
        'https://nimbus.example.com/applications',
        '_blank',
        'noopener,noreferrer',
    );
});

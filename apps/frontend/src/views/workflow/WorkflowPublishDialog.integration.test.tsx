import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowPublishDialog } from './WorkflowPublishDialog';

vi.unmock('@gate/gate-ui');
beforeEach(() => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
});
it('renders the real publish dialog without loading binding targets', () => {
    const onPublish = vi.fn();
    render(<ThemeProvider><WorkflowPublishDialog open onOpenChange={vi.fn()} publishing={false} onPublish={onPublish} /></ThemeProvider>);
    expect(screen.queryByRole('combobox')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '确认发布' }));
    expect(onPublish).toHaveBeenCalledWith({});
});

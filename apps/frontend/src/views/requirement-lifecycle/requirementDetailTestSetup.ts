import { createElement } from 'react';
import { vi } from 'vitest';
import * as ui from '@gate/gate-ui';

// Extend the common UI primitive fakes only for this integration suite.
vi.doMock('@gate/gate-ui', () => ({
    ...ui,
    showNotification: vi.fn(),
    SearchSelect: ({ data, value, onChange, placeholder }: {
        data: Array<{ value: string; label: string }>;
        value?: string;
        onChange: (value: string) => void;
        placeholder: string;
    }) => createElement('select', {
        'aria-label': placeholder,
        value: value ?? '',
        onChange: (event: { target: HTMLSelectElement }) => onChange(event.target.value),
    }, [createElement('option', { key: '', value: '' }, placeholder),
        ...data.map(option => createElement('option', { key: option.value, value: option.value }, option.label))]),
}));

import { afterEach, expect, test } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { MaterialDetails } from './MaterialDetails';
afterEach(cleanup);
test('custom fields use configured labels, preserve zero/false, and escape markup', () => {
    const { container } = render(<MaterialDetails metadata={{ arbitrary: '<img src=x onerror=alert(1)>', score: 0, enabled: false, hidden: '不展示' }} display={{ detailFields: [{ field: 'arbitrary', label: '用途' }, { field: 'score', label: '分数' }, { field: 'enabled', label: '启用' }] }} />);
    expect(screen.getByText('用途：<img src=x onerror=alert(1)>')).toBeTruthy();
    expect(screen.getByText('分数：0')).toBeTruthy(); expect(screen.getByText('启用：false')).toBeTruthy();
    expect(container.querySelector('img')).toBeNull(); expect(screen.queryByText('不展示')).toBeNull();
});
test.each([undefined, {}, { detailFields: [] }, { detailFields: 'bad' }, { detailFields: [{ field: 'x', label: '说明' }], html: true }])('legacy, empty and malformed displays render no details: %j', display => {
    const { container } = render(<MaterialDetails metadata={{ x: 'private' }} display={display} />);
    expect(container.textContent).toBe('');
});
test('missing, null, whitespace and object fields are not rendered', () => {
    const { container } = render(<MaterialDetails metadata={{ nil: null, blank: ' ', nested: {} }} display={{ detailFields: ['missing', 'nil', 'blank', 'nested', 'toString'].map(field => ({ field, label: field })) }} />);
    expect(container.textContent).toBe('');
});

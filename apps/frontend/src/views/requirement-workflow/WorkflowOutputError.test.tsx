import { afterEach, expect, test } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { WorkflowOutputError } from './WorkflowOutputError';

afterEach(cleanup);
test('explains recovery with optional details and resets disclosure for a new failure', () => {
    const view = render(<WorkflowOutputError error="JSON Schema 不匹配" />);
    expect(screen.getByRole('alert').textContent).toContain('请在对话中要求 AI 按当前节点要求重新生成。');
    const details = screen.getByText('查看详情').closest('details')!;
    expect(details.open).toBe(false);
    fireEvent.click(screen.getByText('查看详情'));
    expect(details.open).toBe(true);
    expect(screen.getByText('JSON Schema 不匹配')).toBeTruthy();
    view.rerender(<WorkflowOutputError error="文件引用无效" />);
    expect(screen.getByText('查看详情').closest('details')!.open).toBe(false);
    expect(screen.queryByText('JSON Schema 不匹配')).toBeNull();
    view.rerender(<WorkflowOutputError error={null} />);
    expect(screen.queryByRole('alert')).toBeNull();
});

import { afterEach, expect, test } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { WorkflowProjectionNotice } from './WorkflowProjectionNotice';
afterEach(cleanup);
test('shows specific failed output and preserves successful registration during one repair', () => {
    render(<WorkflowProjectionNotice projection={{ status: 'FAILED', error: '旧汇总错误', savedOutputIds: ['doc'], issues: [{ outputId: 'structured', outputName: '检索结果', message: 'data.items is required', repairable: true }], repairState: 'QUEUED' }} />);
    expect(screen.getByText('已保存 1 项产物，以下产物未保存。')).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toBe('检索结果：data.items is required');
    expect(screen.queryByText('旧汇总错误')).toBeNull();
    expect(screen.getByText(/正在自动修复产物格式（仅一次）/)).toBeTruthy();
});
test('legacy failures still display, and success has no error notice', () => {
    const { rerender, container } = render(<WorkflowProjectionNotice projection={{ status: 'FAILED', error: '原校验错误' }} />);
    expect(screen.getByRole('alert').textContent).toBe('原校验错误');
    rerender(<WorkflowProjectionNotice projection={{ status: 'SUCCEEDED', issues: [], savedOutputIds: ['doc'] }} />);
    expect(container.textContent).toBe('');
});
test('failed repair reports the limit without offering another automatic attempt', () => {
    render(<WorkflowProjectionNotice projection={{ status: 'FAILED', issues: [{ message: '<script>bad</script>', repairable: true }], repairState: 'FAILED', repairMessage: '已自动修复一次，仍有产物未通过，请继续对话处理' }} />);
    expect(screen.getByRole('status').textContent).toContain('已自动修复一次');
    expect(screen.queryByRole('button')).toBeNull();
    expect(document.querySelector('script')).toBeNull();
});

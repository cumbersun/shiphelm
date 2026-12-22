import { expect, test, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { TaskCreateAttributes } from './TaskCreateAttributes';
import { newTaskDraft } from './taskManagementModel';

// Gate Avatar prioritizes children over src. Keep that component contract at the boundary.
vi.mock('@gate/gate-ui', () => ({
    Avatar: ({ children, src, name }: any) => children || <img src={src} alt={name} />,
    Input: () => null,
    Tooltip: ({ children }: any) => children,
}));
const props = {
    value: newTaskDraft({ spaceId: 's', userId: 'u', userName: 'Leavy-RD-AI' }),
    onChange: vi.fn(), options: { users: [], businessLines: [], iterations: [], canCreate: true },
    disabled: false, creatorName: 'Leavy-RD-AI',
};
test('创建人有头像时渲染图片，无头像时显示首字母', () => {
    const view = render(<TaskCreateAttributes {...props} creatorAvatarUrl="https://example.com/avatar.png" />);
    expect(screen.getByRole('img', { name: 'Leavy-RD-AI' }).getAttribute('src')).toBe('https://example.com/avatar.png');
    view.rerender(<TaskCreateAttributes {...props} />);
    expect(screen.queryByRole('img', { name: 'Leavy-RD-AI' })).toBeNull();
    expect(screen.getByText('L')).toBeTruthy();
});

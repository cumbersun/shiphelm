import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { PropertyMembersPreview } from './PropertyMembersPreview';

const users = Array.from({ length: 6 }, (_, i) => ({ userId: String(i), label: `完整姓名-${i}-Codrive-开发团队` }));
describe('头像属性信息预览', () => {
    it('悬停展示所有人员完整姓名，鼠标可移入浮层，离开后关闭', async () => {
        const user = userEvent.setup();
        render(<PropertyMembersPreview users={users}><button>头像</button></PropertyMembersPreview>);
        await user.hover(screen.getByRole('button'));
        const preview = await screen.findByRole('dialog', { name: '已选人员 · 共 6 人' });
        expect(within(preview).getAllByRole('listitem')).toHaveLength(6);
        expect(within(preview).getByText(users[5].label)).toBeTruthy();
        await user.hover(preview);
        expect(screen.getByRole('dialog')).toBeTruthy();
        await user.unhover(preview);
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    });
    it('单人键盘聚焦可查看，Esc 只关闭预览且不丢失焦点，点击保留编辑行为', async () => {
        const user = userEvent.setup(), edit = vi.fn(), outer = vi.fn();
        render(<div onKeyDown={outer}><PropertyMembersPreview users={[users[0]]}><button onClick={edit}>编辑人员</button></PropertyMembersPreview></div>);
        await user.tab();
        await screen.findByRole('dialog');
        await user.keyboard('{Escape}');
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(document.activeElement).toBe(screen.getByRole('button'));
        expect(outer).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button'));
        expect(edit).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('dialog')).toBeNull();
    });
    it('空值或编辑中不显示预览；只读人员仍可键盘查看', async () => {
        const { rerender } = render(<PropertyMembersPreview users={[]}><button>头像</button></PropertyMembersPreview>);
        fireEvent.focus(screen.getByRole('button')); expect(screen.queryByRole('dialog')).toBeNull();
        rerender(<PropertyMembersPreview users={users} disabled><button>头像</button></PropertyMembersPreview>);
        fireEvent.focus(screen.getByRole('button')); expect(screen.queryByRole('dialog')).toBeNull();
        rerender(<PropertyMembersPreview users={users} readOnly><span>头像</span></PropertyMembersPreview>);
        fireEvent.focus(screen.getByLabelText('查看已选人员'));
        await screen.findByRole('dialog');
    });
});

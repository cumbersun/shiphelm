import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { SaveViewDialog, type SaveViewPayload } from './SaveViewDialog';

const collaboratorOptions = [
    { value: 'u1', label: '张三' },
    { value: 'u2', label: '李四' },
];

describe('SaveViewDialog', () => {
    it('renders the shared save-view modal title and submits trimmed view data', () => {
        const submissions: SaveViewPayload[] = [];
        render(
            <SaveViewDialog
                open
                initialName="  BUG 视图  "
                collaboratorOptions={collaboratorOptions}
                onCancel={() => undefined}
                onSubmit={(payload) => { submissions.push(payload); }}
            />,
        );

        expect(screen.getByTestId('gate-modal-title').textContent).toBe('存为视图');
        expect(screen.getByPlaceholderText('请输入视图名称')).toBeTruthy();

        fireEvent.change(screen.getAllByRole('listbox', { name: '搜索人员' })[0], { target: { value: 'u1' } });
        fireEvent.click(screen.getByDisplayValue('specified'));
        fireEvent.change(screen.getAllByRole('listbox', { name: '搜索人员' })[1], { target: { value: 'u2' } });
        fireEvent.change(screen.getByDisplayValue('个人'), { target: { value: 'space' } });
        fireEvent.click(screen.getByText('保存'));

        expect(submissions).toEqual([
            {
                name: 'BUG 视图',
                visibility: 'specified',
                collaborators: [
                    { type: 'user', id: 'u1', name: '张三', role: 'editor' },
                    { type: 'user', id: 'u2', name: '李四', role: 'viewer' },
                ],
                nav: { pinned: true, scope: 'space' },
            },
        ]);
    });

    it('blocks specified visibility submission until a collaborator or member is selected', () => {
        const submissions: SaveViewPayload[] = [];
        render(
            <SaveViewDialog
                open
                initialName="我的视图"
                collaboratorOptions={collaboratorOptions}
                onCancel={() => undefined}
                onSubmit={(payload) => { submissions.push(payload); }}
            />,
        );

        fireEvent.click(screen.getByDisplayValue('specified'));
        expect(screen.getByText('请至少选择一位协作者或成员')).toBeTruthy();
        fireEvent.click(screen.getByText('保存'));

        expect(submissions).toEqual([]);
    });

    it('closes after successful submit in uncontrolled mode even if parent follow-up work continues', async () => {
        const submitGate = Promise.resolve();
        const refreshGate = new Promise<void>(() => undefined);
        const onSubmit = vi.fn(async () => {
            await submitGate;
            void refreshGate;
        });

        render(
            <SaveViewDialog
                initialName="BUG 视图"
                onSubmit={onSubmit}
            />,
        );

        fireEvent.click(screen.getByText('存为视图'));
        expect(screen.getByTestId('gate-modal')).toBeTruthy();

        fireEvent.click(screen.getByText('保存'));

        await waitFor(() => {
            expect(onSubmit).toHaveBeenCalledTimes(1);
            expect(screen.queryByTestId('gate-modal')).toBeNull();
        });
    });
});

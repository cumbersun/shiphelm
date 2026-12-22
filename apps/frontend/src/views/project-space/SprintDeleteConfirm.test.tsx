import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { SprintDeleteConfirm } from './SprintDeleteConfirm';

function renderConfirm(onConfirm = vi.fn()) {
    render(
        <div>
            <SprintDeleteConfirm
                title="删除迭代"
                description="删除后该迭代及对应日历阶段会一并移除，确认删除？"
                onConfirm={onConfirm}
            >
                <button type="button" aria-label="删除 迭代A">删除</button>
            </SprintDeleteConfirm>
            <button type="button">页面其他区域</button>
        </div>,
    );
    return onConfirm;
}

it('opens beside the delete button and closes without deleting', () => {
    const onConfirm = renderConfirm();
    fireEvent.click(screen.getByRole('button', { name: '删除 迭代A' }));
    expect(screen.getByRole('dialog', { name: '删除迭代' })).toBeTruthy();
    expect(screen.getByText('删除后该迭代及对应日历阶段会一并移除，确认删除？')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.queryByRole('dialog', { name: '删除迭代' })).toBeNull();
    expect(onConfirm).not.toHaveBeenCalled();
});

it('deletes from the confirm action and closes on escape or an outside click', () => {
    const onConfirm = renderConfirm();
    fireEvent.click(screen.getByRole('button', { name: '删除 迭代A' }));
    fireEvent.click(within(screen.getByRole('dialog', { name: '删除迭代' })).getByRole('button', { name: '删除' }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('dialog', { name: '删除迭代' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '删除 迭代A' }));
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.queryByRole('dialog', { name: '删除迭代' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '删除 迭代A' }));
    fireEvent.pointerDown(screen.getByRole('button', { name: '页面其他区域' }));
    expect(screen.queryByRole('dialog', { name: '删除迭代' })).toBeNull();
    expect(onConfirm).toHaveBeenCalledTimes(1);
});

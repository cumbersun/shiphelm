import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import type { BoardAssignee, BoardCard } from '@/api/workbenchApi';
import { WorkbenchCard } from './WorkbenchCard';

vi.unmock('@gate/gate-ui');
vi.unmock('@gate/popover');
vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: () => ({ data: { list: [{ id: 'c', username: '搜索成员C' }] }, isFetching: false }),
}));

beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});

const assignees: BoardAssignee[] = [{ id: 'a', name: '经办人A' }, { id: 'b', name: '经办人B' }];
const initialCard: BoardCard = {
    id: 'bug', kind: 'bug', title: '多人经办Bug', priority: 'P1', status: 'pending', hasMaterials: false,
    updatedAt: 'now', assignee: assignees[0], assignees, assigneeUserIds: ['a', 'b'],
};

function Harness({ save, initial = initialCard }: { save: (next: BoardAssignee[]) => Promise<void>; initial?: BoardCard }) {
    const [card, setCard] = useState(initial);
    return <ThemeProvider><WorkbenchCard card={card} users={[]} onOpen={vi.fn()} onTitleChange={vi.fn()} onScheduleChange={vi.fn()}
        onAssigneeChange={async (_, value) => {
            const next = Array.isArray(value) ? value : [value];
            await save(next);
            setCard({ ...card, assignee: next[0], assignees: next, assigneeUserIds: next.map(user => user.id) });
        }} /></ThemeProvider>;
}

async function openPicker() {
    await waitFor(() => expect((screen.getByRole('button', { name: '负责人' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '负责人' }));
}

it('checks every Bug assignee even outside the users page, and removes only the unchecked member', async () => {
    const save = vi.fn().mockResolvedValue(undefined);
    render(<Harness save={save} />);
    await openPicker();
    expect((await screen.findByRole('option', { name: '经办人A' })).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('option', { name: '经办人B' }).getAttribute('aria-selected')).toBe('true');
    fireEvent.click(screen.getByRole('option', { name: '经办人B' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith([assignees[0]]));
    await openPicker();
    expect((await screen.findByRole('option', { name: '经办人A' })).getAttribute('aria-selected')).toBe('true');
    expect(screen.getByLabelText('执行人：经办人A')).toBeTruthy();
    // 与 Bug 详情一致，不能取消最后一位经办人。
    fireEvent.click(screen.getByRole('option', { name: '经办人A' }));
    expect(save).toHaveBeenCalledTimes(1);
});

it('adds a searched member while retaining both existing assignees and their display names', async () => {
    const save = vi.fn().mockResolvedValue(undefined);
    render(<Harness save={save} />);
    await openPicker();
    fireEvent.change(screen.getByPlaceholderText('搜索负责人'), { target: { value: '搜索成员C' } });
    fireEvent.click(await screen.findByRole('option', { name: '搜索成员C' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith([...assignees, { id: 'c', name: '搜索成员C' }]));
    await openPicker();
    for (const name of ['经办人A', '经办人B', '搜索成员C']) {
        expect((await screen.findByRole('option', { name })).getAttribute('aria-selected')).toBe('true');
    }
});

it('keeps the full selection after a failed save', async () => {
    const save = vi.fn().mockRejectedValue(new Error('save failed'));
    render(<Harness save={save} />);
    await openPicker();
    fireEvent.click(await screen.findByRole('option', { name: '经办人B' }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    await openPicker();
    for (const name of ['经办人A', '经办人B']) {
        expect((await screen.findByRole('option', { name })).getAttribute('aria-selected')).toBe('true');
    }
});

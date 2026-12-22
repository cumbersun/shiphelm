import { afterEach, expect, test, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { EntityStatusDuration } from './EntityStatusDuration';
import { formatEntityActiveDays, formatStatusDuration } from './entityActiveDays';
import { formatProjectActiveDays } from '@/views/project-space/project-manage/table/ProjectSpaceProjectsPageModel';

const now = Date.parse('2026-11-04T12:00:00Z');
afterEach(() => { vi.restoreAllMocks(); });

test('uses creation first, update as fallback, and accepts seconds, milliseconds and ISO dates', () => {
    const created = now - 2.5 * 86_400_000;
    for (const createdAt of [created, created / 1000, new Date(created).toISOString()]) {
        expect(formatEntityActiveDays({ createdAt, updatedAt: now }, false, now)).toBe('已进行 2 天');
    }
    expect(formatEntityActiveDays({ updatedAt: created }, false, now)).toBe('已进行 2 天');
    expect(formatEntityActiveDays({ createdAt: now }, false, now)).toBe('已进行 1 天');
    expect(formatEntityActiveDays({ createdAt: now + 86_400_000 }, false, now)).toBe('已进行 1 天');
    expect(formatEntityActiveDays({}, false, now)).toBe('');
    expect(formatEntityActiveDays({ createdAt: 'invalid' }, false, now)).toBe('');
    expect(formatEntityActiveDays({}, true, now)).toBe('未开始');
});

test('shows active age, hides ended ages, and updates copy when BUG status changes', () => {
    vi.spyOn(Date, 'now').mockReturnValue(now);
    const entity = { createdAt: now - 3 * 86_400_000, updatedAt: now };
    const view = render(<EntityStatusDuration kind="requirement" status="in_progress" entity={entity}><span>评审中</span></EntityStatusDuration>);
    expect(screen.getByText('评审中')).toBeTruthy();
    expect(screen.getByText('已进行 3 天').getAttribute('title')).toBe('已进行 3 天');
    view.rerender(<EntityStatusDuration kind="requirement" status="completed" entity={entity}><span>已完成</span></EntityStatusDuration>);
    expect(screen.getByText('已完成')).toBeTruthy();
    expect(screen.queryByText('已进行 3 天')).toBeNull();
    for (const [status, label, secondary] of [
        ['new', '新建', '未开始'],
        ['handling', '处理中', '已进行 3 天'],
        ['resolved', '已解决', '待确认'],
        ['closed', '已关闭', ''],
        ['reopened', '重新打开', '已进行 3 天'],
        ['suspended', '已挂起', ''],
    ]) {
        view.rerender(<EntityStatusDuration kind="bug" status={status} entity={entity}><span>{label}</span></EntityStatusDuration>);
        expect(screen.getByText(label)).toBeTruthy();
        expect(view.container.textContent).toBe(label + secondary);
    }
});

test('covers all lifecycle states without using modification time as completion time', () => {
    const entity = { createdAt: now - 3 * 86_400_000, updatedAt: now };
    for (const status of ['completed', 'terminated']) {
        expect(formatStatusDuration('requirement', status, entity, now)).toBe('');
    }
    for (const status of ['closed', 'rejected', 'suspended', 'unknown', undefined]) {
        expect(formatStatusDuration('bug', status, entity, now)).toBe('');
    }
    for (const status of ['handling', 'verifying', 'reopened']) {
        expect(formatStatusDuration('bug', status, entity, now)).toBe('已进行 3 天');
    }
    expect(formatStatusDuration('bug', 'resolved', {}, now)).toBe('待确认');
    expect(formatStatusDuration('bug', 'new', {}, now)).toBe('未开始');
    expect(formatStatusDuration('bug', 'handling', {}, now)).toBe('');
    expect(formatStatusDuration('requirement', 'in_progress', {}, now)).toBe('');
    vi.spyOn(Date, 'now').mockReturnValue(now);
    for (const status of ['closed', 'cancelled', 'terminated', 'done', 'completed']) {
        expect(formatProjectActiveDays({ ...entity, status })).toBe('');
    }
    for (const status of ['pending_approval', 'approved', 'todo', 'planning', 'design']) {
        expect(formatProjectActiveDays({ ...entity, status })).toBe('未开始');
    }
    for (const status of ['executing', 'verifying', 'pending_closure', 'doing', 'in_progress']) {
        expect(formatProjectActiveDays({ ...entity, status })).toBe('已进行 3 天');
    }
});

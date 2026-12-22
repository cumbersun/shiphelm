import { cleanup, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ActivityTimelineItem } from '@/api/activityApi';
import { ActivitySystemEventLine } from './ActivitySystemEventLine';

vi.mock('@gate/gate-ui', () => ({
    Avatar: ({ name, src }: { name?: string; src?: string }) => <span data-avatar-src={src}>{name}</span>,
    Tooltip: ({ children, label }: { children: ReactNode; label?: ReactNode }) => (
        <span data-tooltip={String(label ?? '')}>{children}</span>
    ),
}));

vi.mock('@/api/requirementApi', () => ({
    useAllUsersQuery: () => ({ data: [{ id: 'reviewer-1', username: 'Current name', avatarUrl: 'https://avatar/reviewer' }] }),
}));

const baseItem: ActivityTimelineItem = {
    id: 'evt-1',
    objectType: 'requirement',
    objectId: 'req-1',
    itemType: 'system_event',
    occurredAt: Date.now(),
    createdAt: Date.now(),
    actor: { id: 'u1', type: 'user', name: 'Mikin-UI', avatarUrl: 'https://avatar' },
};

describe('ActivitySystemEventLine', () => {
    afterEach(() => {
        vi.useRealTimers();
        cleanup();
    });

    it.each(['requirement', 'mission'] as const)('renders the acceptance reviewer with the shared avatar and historical name for %s', objectType => {
        const { container } = render(<ActivitySystemEventLine item={{ ...baseItem, objectType,
            eventType: 'product_acceptance.task_created',
            detailTarget: { targetType: 'relation', objectType: 'mission', objectId: 'review-id', missionNo: 'TASK-9001', spaceId: 'review-space', reviewerId: 'reviewer-1', reviewerName: 'Sara（PD）' },
            detail: { sentence: { template: 'action', verb: '创建了产品验收复核任务 · TASK-9001（经办人 Sara（PD））' } },
        }} />);
        expect(container.querySelector('[data-avatar-src="https://avatar/reviewer"]')).toBeTruthy();
        expect(container.textContent).toContain('经办人为');
        expect(container.textContent).not.toContain('Current name');
        expect(container.querySelector('.activity-event__value')?.textContent).toContain('Sara（PD）');
        if (objectType === 'requirement') expect(screen.getByRole('link', { name: 'TASK-9001' })).toBeTruthy();
    });

    it('keeps legacy acceptance text without structured reviewer identity readable', () => {
        const { container } = render(<ActivitySystemEventLine item={{ ...baseItem,
            eventType: 'product_acceptance.task_created',
            detail: { sentence: { template: 'action', verb: '创建了产品验收复核任务（经办人 Sara）' } },
        }} />);
        expect(container.textContent).toContain('创建了产品验收复核任务（经办人 Sara）');
    });

    it.each(['task_created', 'task_completed'])('uses the website icon for the system actor of %s', kind => {
        const { container } = render(<ActivitySystemEventLine item={{ ...baseItem,
            actor: { id: 'system', type: 'system', name: 'Codrive 系统' },
            eventType: `product_acceptance.${kind}`,
            detail: { sentence: { template: 'action', verb: '产品验收复核任务 MIS-0093 已完成' } },
        }} />);
        expect(container.querySelector('.activity-thread__actor [data-avatar-src]')?.getAttribute('data-avatar-src')).toBe('/logo-favicon.png');
    });

    it('keeps the historical name and avatar fallback when the reviewer is absent from the directory', () => {
        const { container } = render(<ActivitySystemEventLine item={{ ...baseItem,
            eventType: 'product_acceptance.task_created',
            detailTarget: { reviewerId: 'former-reviewer', reviewerName: 'Sara' },
            detail: { sentence: { template: 'action', verb: '创建了产品验收复核任务（经办人 Sara）' } },
        }} />);
        expect(container.querySelector('.activity-event__value')?.textContent).toContain('Sara');
        expect(container.textContent).toContain('经办人为');
    });

    it.each([
        ['task_created', '创建了产品验收复核任务 【产品验收复核】需求 · TASK-9001（经办人 Sara）'],
        ['result_confirmed', '确认验收结果为「通过」（任务 TASK-9001）'],
        ['result_changed', '将验收结果从「通过」变更为「条件通过」（任务 TASK-9001）'],
        ['task_completed', '产品验收复核任务 TASK-9001 已完成'],
    ])('renders the %s acceptance task number as the independent Mission link', (kind, verb) => {
        render(<ActivitySystemEventLine item={{...baseItem, eventType: `product_acceptance.${kind}`,
            detailTarget: {targetType: 'relation', objectType: 'mission', objectId: 'review-id', missionNo: 'TASK-9001', spaceId: 'review-space'},
            detail: {sentence: {template: 'action', verb}},
        }} />);
        const link = screen.getByRole('link', {name: 'TASK-9001'});
        expect(link.getAttribute('href')).toBe('/project-space/tasks?spaceId=review-space&independentTask=review-id');
        expect(link.getAttribute('target')).toBe('_blank');
        expect(link.getAttribute('rel')).toBe('noopener noreferrer');
        expect(link.closest('.activity-event__fragment')?.textContent).toBe(verb);
    });

    it.each([{deleted: true, spaceId: 'old-space'}, {spaceId: ''}])('keeps an unavailable review number readable without a link', target => {
        render(<ActivitySystemEventLine item={{...baseItem, eventType: 'product_acceptance.task_completed',
            detailTarget: {targetType: 'relation', objectType: 'mission', objectId: 'review-id', missionNo: 'TASK-9001', ...target},
            detail: {sentence: {template: 'action', verb: '产品验收复核任务 TASK-9001 已完成'}},
        }} />);
        expect(screen.getByText(/TASK-9001/)).toBeTruthy();
        expect(screen.queryByRole('link')).toBeNull();
    });

    it('links the complete acceptance task title and number using the existing relation style', () => {
        const title = '【产品验收复核】REQ-4375 正常需求流程与PD验收入口';
        render(<ActivitySystemEventLine item={{ ...baseItem,
            eventType: 'product_acceptance.task_created',
            detailTarget: { targetType: 'relation', objectType: 'mission', objectId: 'review-id', missionNo: 'MIS-0093', title, spaceId: 'review-space', reviewerId: 'reviewer-1', reviewerName: 'Sara' },
            detail: { sentence: { template: 'action', verb: `创建了产品验收复核任务 ${title} · MIS-0093（经办人 Sara）` } },
        }} />);
        const link = screen.getByRole('link', { name: `${title} · MIS-0093` });
        expect(link.getAttribute('href')).toBe('/project-space/tasks?spaceId=review-space&independentTask=review-id');
        expect(link.classList.contains('no-underline')).toBe(true);
        expect(link.textContent).not.toContain('创建了产品验收复核任务');
        expect(link.textContent).not.toContain('Sara');
        expect(link.getAttribute('data-activity-relation-link')).toBe('true');
    });

    describe.each(['requirement'] as const)('%s acceptance result events', objectType => {
        it.each([
            ['result_confirmed', '确认验收结果为「通过」（任务 MIS-0093）'],
            ['result_changed', '将验收结果从「通过」变更为「条件通过」（任务 MIS-0093）'],
            ['task_completed', '产品验收复核任务 MIS-0093 已完成'],
        ])('shows a full clickable title and preserves the %s outcome', (kind, verb) => {
            const title = '【产品验收复核】REQ-4375 正常需求流程';
            const { container } = render(<ActivitySystemEventLine item={{ ...baseItem, objectType,
                eventType: `product_acceptance.${kind}`,
                detail: { sentence: { template: 'action', verb }, detailTarget: {
                    targetType: 'relation', objectType: 'mission', objectId: 'review-id', spaceId: 'review-space', missionNo: 'MIS-0093', title,
                } },
            }} />);
            const link = screen.getByRole('link', { name: `${title} · MIS-0093` });
            expect(link.getAttribute('href')).toBe('/project-space/tasks?spaceId=review-space&independentTask=review-id');
            expect(link.getAttribute('target')).toBe('_blank');
            expect(link.closest('.activity-event__fragment')?.textContent).toBe(verb.replace('MIS-0093', `${title} · MIS-0093`));
            expect(container.querySelector('.activity-thread__actor')?.textContent).toContain('Mikin-UI');
        });
    });

    describe.each(['mission', 'task'] as const)('%s acceptance events omit self references', objectType => {
        it.each([
            ['task_created', '创建了产品验收复核任务 【产品验收复核】需求 · MIS-0093（经办人 Sara）', '创建了产品验收复核任务'],
            ['result_confirmed', '确认验收结果为「通过」（任务 MIS-0093）', '确认验收结果为「通过」'],
            ['result_changed', '将验收结果从「通过」变更为「条件通过」（任务 MIS-0093）', '将验收结果从「通过」变更为「条件通过」'],
            ['task_completed', '产品验收复核任务 MIS-0093 已完成', '产品验收复核任务已完成'],
        ])('shows only the %s action and keeps the actor', (kind, verb, expected) => {
            const {container} = render(<ActivitySystemEventLine item={{...baseItem, objectType,
                eventType:`product_acceptance.${kind}`,
                detailTarget:{targetType:'relation',objectType:'mission',objectId:'review-id',spaceId:'review-space',missionNo:'MIS-0093',title:'【产品验收复核】需求',reviewerId:'reviewer-1',reviewerName:'Sara'},
                detail:{sentence:{template:'action',verb}},
            }} />);
            expect(container.textContent).toContain(expected);
            expect(container.textContent).not.toContain('MIS-0093');
            expect(container.textContent).not.toContain('【产品验收复核】需求');
            expect(screen.queryByRole('link')).toBeNull();
            expect(container.querySelector('.activity-thread__actor')?.textContent).toContain('Mikin-UI');
            if (kind === 'task_created') expect(container.textContent).toContain('经办人为');
        });
    });

    it('keeps the complete task label readable without linking an unavailable target', () => {
        const title = '【产品验收复核】REQ-4375 正常需求流程';
        const { container } = render(<ActivitySystemEventLine item={{ ...baseItem,
            eventType: 'product_acceptance.task_completed',
            detailTarget: { targetType: 'relation', objectType: 'mission', objectId: 'review-id', missionNo: 'MIS-0093', title, deleted: true },
            detail: { sentence: { template: 'action', verb: '产品验收复核任务 MIS-0093 已完成' } },
        }} />);
        expect(container.textContent).toContain(`${title} · MIS-0093`);
        expect(screen.queryByRole('link')).toBeNull();
    });

    it.each([
        ['bug', '/project-space/bugs/target-1?spaceId=space-1'],
        ['requirement', '/project-space/requirements-v2?spaceId=space-1&previewRequirementId=target-1'],
    ] as const)('opens a revalidated feedback %s relation in a new tab', (objectType, href) => {
        render(<ActivitySystemEventLine item={{
            ...baseItem, objectType: 'feedback', eventType: 'feedback_link',
            detail: { sentence: { template: 'set', verb: '将关联项设置为' }, changes: [{ field: 'links', newDisplay: {
                type: 'relation', display: '关联对象标题', raw: 'target-1', relationTarget: { objectType, objectId: 'target-1', spaceId: 'space-1' },
            } }] },
        }} />);
        const link = screen.getByRole('link', { name: '关联对象标题' });
        expect(link.getAttribute('href')).toBe(href);
        expect(link.getAttribute('target')).toBe('_blank');
        expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    });

    it('shows an unavailable feedback relation without a stale clickable target', () => {
        render(<ActivitySystemEventLine item={{
            ...baseItem, objectType: 'feedback', eventType: 'feedback_unlink',
            detailTarget: { targetType: 'relation', objectType: 'requirement', objectId: 'deleted', spaceId: 'space-1' },
            detail: { sentence: { template: 'clear', verb: '解除关联' }, changes: [{ field: 'links', oldDisplay: {
                type: 'relation', display: '需求（已删除或不可访问）', raw: 'deleted',
            } }] },
        }} />);
        expect(screen.getByText('需求（已删除或不可访问）')).toBeTruthy();
        expect(screen.queryByRole('link')).toBeNull();
    });

    it('puts exact time and timezone in the system event time Tooltip', () => {
        const item: ActivityTimelineItem = {
            ...baseItem,
            occurredAt: 1_700_000_000,
            createdAt: 1_700_000_000,
            detail: { sentence: { template: 'action', verb: '创建了需求' } },
        };

        const { container } = render(<ActivitySystemEventLine item={item} />);

        expect(container.querySelector('[data-tooltip]')?.getAttribute('data-tooltip')).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \(UTC[+-]\d{1,2}(?::\d{2})?\)$/);
    });

    it('renders system event content and time at 12px', () => {
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    occurredAt: 1_700_000_000,
                    createdAt: 1_700_000_000,
                    reason: '补充说明',
                    detail: { sentence: { template: 'action', verb: '创建了需求' } },
                }}
            />,
        );

        expect(screen.getByText('创建了需求').className).toContain('text-[12px]');
        expect(screen.getByText('补充说明').className).toContain('text-[12px]');
        expect(container.querySelector('time')?.className).toContain('text-[12px]');
        expect(screen.getAllByText('Mikin-UI').some((node) => node.className.includes('activity-thread__actor-name'))).toBe(true);
    });


    it('composes a from-to priority change from display tokens', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_priority_changed',
                    summary: 'Mikin-UI 将优先级从「中 P2」变更为「高 P1」',
                    detail: {
                        sentence: { template: 'from_to', verb: '将优先级从', connector: '变更为' },
                        changes: [{
                            field: 'priority',
                            label: '优先级',
                            oldDisplay: { type: 'priority', display: '中 P2', colorToken: '--tag-priority-p2-fg' },
                            newDisplay: { type: 'priority', display: '高 P1', colorToken: '--tag-priority-p1-fg' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将优先级从')).toBeTruthy();
        expect(screen.getByText('中 P2')).toBeTruthy();
        expect(screen.getByText('变更为')).toBeTruthy();
        expect(screen.getByText('高 P1')).toBeTruthy();
        expect(screen.queryByText(/Mikin-UI 将优先级/)).toBeNull();
    });

    it.each([
        ['测试中', undefined, '将需求状态从排期中变更为测试中'],
        ['发布中', '发布中', '将需求状态从排期中变更为发布中'],
        ['', undefined, '自动完成了「评估排期」'],
    ])('renders the recorded scheduling transition and reason (%s)', (newValue, display, action) => {
        const { container } = render(<ActivitySystemEventLine item={{
            ...baseItem,
            actor: { id: '', type: 'system', name: 'Codrive 系统' },
            eventType: 'requirement_node_completed',
            reason: '开发联调、测试验证均已完成',
            detailTarget: { nodeTitle: '评估排期' },
            detail: {
                sentence: { template: 'from_to', verb: '将需求状态从', connector: '变更为' },
                changes: [{
                    field: 'status', oldDisplay: { type: 'text', display: '排期中' },
                    newValue, newDisplay: display ? { type: 'text', display } : undefined,
                }],
            },
        }} />);
        expect(container.querySelector('.activity-event__description')?.textContent)
            .toContain(action + '，原因是开发联调、测试验证均已完成。');
    });

    it('renders requirement node completion with the requirement status from-to copy', () => {
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_node_completed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将需求状态从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'text', display: '技术方案' },
                            newDisplay: { type: 'text', display: '开发实现' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将需求状态从')).toBeTruthy();
        expect(screen.getByText('技术方案')).toBeTruthy();
        expect(screen.getByText('开发实现')).toBeTruthy();
        expect(screen.getByText('变更为')).toBeTruthy();
        const markers = container.querySelectorAll('[data-requirement-node-flow-marker="true"]');
        expect(markers).toHaveLength(2);
        expect(markers[0].className).toContain('bg-[var(--codrive-v5-tag-status-success,#288F30)]');
        expect(screen.getByText('技术方案').parentElement?.querySelector('[data-requirement-node-flow-marker="true"]')).toBeTruthy();
        expect(screen.getByText('开发实现').parentElement?.querySelector('[data-requirement-node-flow-marker="true"]')).toBeTruthy();
    });

    it('renders requirement node rollback as from-to node titles', () => {
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_node_reopened',
                    detail: {
                        sentence: { template: 'from_to', verb: '从', connector: '回滚到' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'text', display: '开发实现' },
                            newDisplay: { type: 'text', display: '技术方案' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('从')).toBeTruthy();
        expect(screen.getByText('开发实现')).toBeTruthy();
        expect(screen.getByText('回滚到')).toBeTruthy();
        expect(screen.getByText('技术方案')).toBeTruthy();
        const markers = container.querySelectorAll('[data-requirement-node-flow-marker="true"]');
        expect(markers).toHaveLength(2);
        expect(screen.getByText('开发实现').parentElement?.querySelector('[data-requirement-node-flow-marker="true"]')).toBeTruthy();
        expect(screen.getByText('技术方案').parentElement?.querySelector('[data-requirement-node-flow-marker="true"]')).toBeTruthy();
    });

    it('renders requirement node rollback reason with prefix', () => {
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_node_reopened',
                    reason: '需求变更：测试未通过需返工',
                    detail: {
                        sentence: { template: 'from_to', verb: '从', connector: '回滚到' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'text', display: '需求验收' },
                            newDisplay: { type: 'text', display: '需求测试1' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('，回滚原因是')).toBeTruthy();
        expect(screen.getByText('需求变更：测试未通过需返工')).toBeTruthy();
        const nodeTitle = screen.getByText('需求测试1');
        const reasonPrefix = screen.getByText('，回滚原因是');
        const rollbackTail = reasonPrefix.parentElement;
        expect(rollbackTail).toBeTruthy();
        expect(rollbackTail?.contains(nodeTitle)).toBe(true);
        expect(container.textContent).toContain('需求测试1，回滚原因是需求变更：测试未通过需返工');
    });

    it('renders requirement status and schedule chips from design tokens', () => {
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_status_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将需求状态从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'status', display: '需求设计', colorToken: '--tag-status-success-fg' },
                            newDisplay: { type: 'status', display: '已完成', colorToken: '--tag-status-muted-fg' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将需求状态从')).toBeTruthy();
        expect(screen.getByText('需求设计')).toBeTruthy();
        expect(screen.getByText('已完成')).toBeTruthy();
        expect(container.querySelectorAll('[data-requirement-node-flow-marker="true"]')).toHaveLength(0);
    });

    it('renders a requirement schedule date with the calendar icon', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_schedule_end_set',
                    detail: {
                        sentence: { template: 'set', verb: '将计划完成时间设置为' },
                        changes: [{
                            field: 'planned_end_at',
                            label: '计划完成时间',
                            newDisplay: { type: 'date', display: '2026/07/20', icon: 'calendar' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将计划完成时间设置为')).toBeTruthy();
        expect(screen.getByText('2026/07/20')).toBeTruthy();
        expect(document.querySelector('[data-event-icon="calendar"]')).toBeTruthy();
    });

    it('renders frozen readable iteration snapshots with circular progress', () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date(2026, 7, 13, 12, 0, 0));
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_iteration_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将所属迭代从', connector: '调整为' },
                        changes: [{
                            field: 'iteration',
                            label: '所属迭代',
                            oldValue: '285ae23c-dc96-4789-bd04-76f17311e78f',
                            newValue: 'eb17f92c-57ca-4a1c-95e4-f797309caa4a',
                            oldDisplay: { type: 'iteration', display: '2026Week41（3.30～4.3）', icon: 'iteration', startAt: '2026-03-30', endAt: '2026-04-03' },
                            newDisplay: { type: 'iteration', display: '2026Week222（8.12～8.14）', icon: 'iteration', startAt: '2026-08-12', endAt: '2026-08-14' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将所属迭代从')).toBeTruthy();
        expect(screen.getByText('2026Week41（3.30～4.3）')).toBeTruthy();
        expect(screen.getByText('调整为')).toBeTruthy();
        expect(screen.getByText('2026Week222（8.12～8.14）')).toBeTruthy();
        expect(screen.queryByText('285ae23c-dc96-4789-bd04-76f17311e78f')).toBeNull();
        expect(screen.queryByText('eb17f92c-57ca-4a1c-95e4-f797309caa4a')).toBeNull();
        const icons = container.querySelectorAll('[data-activity-iteration-progress-icon="true"]');
        expect(icons).toHaveLength(2);
        expect(icons[0].getAttribute('data-iteration-state')).toBe('passed');
        expect(icons[1].getAttribute('data-iteration-state')).toBe('current');
    });

    it.each([
        ['pending', 'canceled', '待启动', '已取消'],
        ['in_progress', 'completed', '处理中', '已完成'],
    ])('临时任务动态将 %s → %s 显示为中文', (from, to, fromLabel, toLabel) => {
        render(<ActivitySystemEventLine item={{ ...baseItem, objectType: 'mission', eventType: 'mission_status_changed', detail: {
            sentence: { template: 'from_to', verb: '将临时任务状态从', connector: '变更为' },
            changes: [{ field: 'status', label: '状态', oldDisplay: { type: 'status', display: from, raw: from }, newDisplay: { type: 'status', display: to } }],
        } }} />);
        expect(screen.getByText(fromLabel)).toBeTruthy();
        expect(screen.getByText(toLabel)).toBeTruthy();
        expect(screen.queryByText(from)).toBeNull();
        expect(screen.queryByText(to)).toBeNull();
    });

    it('localizes raw task status codes', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'task',
                    objectId: 'task-1',
                    eventType: 'task_status_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将任务状态从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'status', display: 'pending', raw: 'pending', colorToken: '--tag-status-warning-fg' },
                            newDisplay: { type: 'status', display: 'completed', raw: 'completed', colorToken: '--tag-status-muted-fg' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('待开始')).toBeTruthy();
        expect(screen.getByText('已完成')).toBeTruthy();
        expect(screen.queryByText('pending')).toBeNull();
    });

    it('composes a requirement creator change with creator context from backend', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_creator_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将创建人从', connector: '变更为' },
                        changes: [{
                            field: 'creator',
                            label: '创建人',
                            oldDisplay: { type: 'user', display: 'Alen-QC', user: { name: 'Alen-QC' } },
                            newDisplay: { type: 'user', display: 'Cassy-QC', user: { name: 'Cassy-QC' } },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将创建人从')).toBeTruthy();
        expect(screen.getAllByText('Alen-QC').length).toBeGreaterThan(0);
        expect(screen.getAllByText('Cassy-QC').length).toBeGreaterThan(0);
        expect(screen.getByText('变更为')).toBeTruthy();
    });

    it('composes a task assignee change through the task system-log line', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'task',
                    objectId: 'task-1',
                    eventType: 'task_assignee_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将执行人从', connector: '变更为' },
                        changes: [{
                            field: 'assignee',
                            label: '执行人',
                            oldDisplay: { type: 'user', display: 'Alen-QC', user: { name: 'Alen-QC' } },
                            newDisplay: { type: 'user', display: 'Cassy-QC', user: { name: 'Cassy-QC' } },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将执行人从')).toBeTruthy();
        expect(screen.getAllByText('Alen-QC').length).toBeGreaterThan(0);
        expect(screen.getAllByText('Cassy-QC').length).toBeGreaterThan(0);
    });

    it('strips a duplicated actor name from legacy summary fallback', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    summary: 'Mikin-UI 创建了该需求',
                }}
            />,
        );
        expect(screen.getByText('创建了该需求')).toBeTruthy();
        expect(screen.queryByText('Mikin-UI 创建了该需求')).toBeNull();
    });

    it('renders bug system-log chips with design-token icons', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_reproducibility_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将是否必现从', connector: '变更为' },
                        changes: [{
                            field: 'reproducible',
                            label: '是否必现',
                            oldDisplay: { type: 'text', display: '必现', icon: 'success' },
                            newDisplay: { type: 'text', display: '偶现', icon: 'subtract' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将是否必现从')).toBeTruthy();
        expect(screen.getByText('必现')).toBeTruthy();
        expect(screen.getByText('偶现')).toBeTruthy();
        expect(document.querySelector('[data-event-icon="success"]')).toBeTruthy();
        expect(document.querySelector('[data-event-icon="subtract"]')).toBeTruthy();
    });

    it('renders bug status and priority chips with color dots', () => {
        const { container } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_status_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将BUG状态从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'status', display: '新建', colorToken: '--tag-status-warning-fg' },
                            newDisplay: { type: 'status', display: '处理中', colorToken: '--tag-status-success-fg' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将BUG状态从')).toBeTruthy();
        expect(screen.getByText('新建')).toBeTruthy();
        expect(screen.getByText('处理中')).toBeTruthy();
        expect(container.querySelectorAll('.size-1\\.5, .rounded-full').length).toBeGreaterThan(0);
    });

    it('renders bug resolve root cause as first fill copy', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_status_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将BUG从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'status', display: 'handling', raw: 'handling', colorToken: '--tag-status-success-fg' },
                            newDisplay: { type: 'status', display: 'resolved', raw: 'resolved', colorToken: '--tag-status-muted-fg' },
                        }, {
                            field: 'root_cause',
                            label: '缺陷根因',
                            newDisplay: { type: 'priority', display: '代码逻辑错误', colorToken: '--tag-priority-p0-fg' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('将BUG从')).toBeTruthy();
        expect(screen.getByText('处理中')).toBeTruthy();
        expect(screen.getByText('已解决')).toBeTruthy();
        expect(screen.getByText('，缺陷根因:')).toBeTruthy();
        expect(screen.getByText('代码逻辑错误')).toBeTruthy();
        expect(screen.queryByText('，缺陷根因从')).toBeNull();
        expect(screen.queryByText('调整为')).toBeNull();
        expect(document.querySelectorAll('[data-color-token]').length).toBe(2);
    });

    it('renders bug resolve root cause as adjustment copy', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_status_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将BUG从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'status', display: 'handling', raw: 'handling' },
                            newDisplay: { type: 'status', display: 'resolved', raw: 'resolved' },
                        }, {
                            field: 'root_cause',
                            label: '缺陷根因',
                            oldDisplay: { type: 'text', display: '代码逻辑错误' },
                            newDisplay: { type: 'text', display: '配置遗漏' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('，缺陷根因从')).toBeTruthy();
        expect(screen.getByText('代码逻辑错误')).toBeTruthy();
        expect(screen.getByText('调整为')).toBeTruthy();
        expect(screen.getByText('配置遗漏')).toBeTruthy();
        expect(screen.queryByText('，缺陷根因调整为:')).toBeNull();
    });

    it('renders a nimbus release sentence link as link text', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    detail: {
                        sentence: {
                            template: 'action',
                            verb: '创建了云枢发布单「[40154](https://nimbus.fulltrust.link/approvals/deploy/40154)」并提交审批，关联发布任务「灰度发布」开始执行',
                        },
                    },
                }}
            />,
        );

        const link = screen.getByRole('link', { name: '40154' });
        expect(link.getAttribute('href')).toBe('https://nimbus.fulltrust.link/approvals/deploy/40154');
        expect(screen.getByText(/创建了云枢发布单/)).toBeTruthy();
        expect(screen.getByText(/开始执行/)).toBeTruthy();
        expect(screen.queryByText(/\[40154\]/)).toBeNull();
    });

    it('renders a markdown link in a field value as link text', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_note_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将缺陷根因从', connector: '调整为' },
                        changes: [{
                            field: 'note',
                            label: '缺陷根因',
                            oldDisplay: { type: 'text', display: '1' },
                            newDisplay: { type: 'text', display: '[gate-aicp](https://nimbus.fulltrust.link/applications/13155)' },
                        }],
                    },
                }}
            />,
        );

        const link = screen.getByRole('link', { name: 'gate-aicp' });
        expect(link.getAttribute('href')).toBe('https://nimbus.fulltrust.link/applications/13155');
        expect(link.getAttribute('target')).toBe('_blank');
        expect(link.getAttribute('rel')).toBe('noreferrer noopener');
        expect(screen.queryByText('[gate-aicp](https://nimbus.fulltrust.link/applications/13155)')).toBeNull();
    });

    it('does not turn an unsafe markdown link into an anchor', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_note_changed',
                    detail: {
                        sentence: { template: 'set', verb: '将缺陷根因设置为' },
                        changes: [{
                            field: 'note',
                            label: '缺陷根因',
                            newDisplay: { type: 'text', display: '[点击](javascript:alert(1))' },
                        }],
                    },
                }}
            />,
        );

        expect(screen.queryByRole('link', { name: '点击' })).toBeNull();
        expect(screen.getByText('点击')).toBeTruthy();
    });

    it('localizes raw bug status codes to the Figma copy', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_status_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '将BUG状态从', connector: '变更为' },
                        changes: [{
                            field: 'status',
                            label: '状态',
                            oldDisplay: { type: 'status', display: 'closed', raw: 'closed' },
                            newDisplay: { type: 'status', display: 'suspended', raw: 'suspended' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('已关闭')).toBeTruthy();
        expect(screen.getByText('已挂起')).toBeTruthy();
        expect(screen.queryByText('closed')).toBeNull();
        expect(screen.queryByText('suspended')).toBeNull();
    });

    it('renders a bug assignee event from user display tokens', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_assignee_changed',
                    detail: {
                        sentence: { template: 'set', verb: '将BUG指派给' },
                        changes: [{
                            field: 'assignee',
                            label: '经办人',
                            oldValue: 'aaaaaaaa-0000-4000-8000-000000000001',
                            newValue: 'bbbbbbbb-0000-4000-8000-000000000002',
                            newDisplay: { type: 'user', display: 'Cassy-QC', user: { id: 'bbbbbbbb-0000-4000-8000-000000000002', name: 'Cassy-QC', avatarUrl: 'https://avatar-cassy' } },
                        }],
                    },
                }}
            />,
        );

        expect(screen.getByText('将BUG指派给')).toBeTruthy();
        expect(screen.getAllByText('Cassy-QC').length).toBeGreaterThan(0);
        expect(screen.queryByText('bbbbbbbb-0000-4000-8000-000000000002')).toBeNull();
    });

    it('renders multi-assignee bug events as structured user chips', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_assignee_changed',
                    detail: {
                        sentence: { template: 'set', verb: '将BUG指派给' },
                        changes: [{
                            field: 'assignee',
                            label: '经办人',
                            newDisplay: {
                                type: 'user',
                                display: 'Steve-Tools-FE-RDJ、Cassy-QC',
                                users: [
                                    { id: 'u-1', name: 'Steve-Tools-FE-RDJ', avatarUrl: 'https://avatar-steve' },
                                    { id: 'u-2', name: 'Cassy-QC', avatarUrl: 'https://avatar-cassy' },
                                ],
                            },
                        }],
                    },
                    summary: 'Mikin-UI 经办人：- → Steve-Tools-FE-RDJ、Cassy-QC',
                }}
            />,
        );

        expect(screen.getByText('将BUG指派给')).toBeTruthy();
        expect(screen.getAllByText('Steve-Tools-FE-RDJ').length).toBeGreaterThan(0);
        expect(screen.getAllByText('Cassy-QC').length).toBeGreaterThan(0);
        expect(screen.queryByText(/经办人：/)).toBeNull();
    });

    it('renders a linked requirement with the rules icon', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_requirement_linked',
                    detail: {
                        sentence: { template: 'append', verb: '关联需求' },
                        changes: [{
                            field: 'requirement',
                            label: '关联需求',
                            newDisplay: { type: 'relation', display: '前端实现', icon: 'rules' },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('关联需求')).toBeTruthy();
        expect(screen.getByText('前端实现')).toBeTruthy();
        expect(document.querySelector('[data-event-icon="rules"]')).toBeTruthy();
    });

    it('renders a linked requirement as a new-window deep link', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    objectType: 'bug',
                    objectId: 'bug-1',
                    eventType: 'bug_requirement_linked',
                    detail: {
                        sentence: { template: 'append', verb: '关联需求' },
                        changes: [{
                            field: 'requirement',
                            label: '关联需求',
                            newDisplay: { type: 'relation', display: '前端实现', icon: 'rules' },
                        }],
                        detailTarget: { targetType: 'relation', objectType: 'requirement', objectId: 'req-1', spaceId: 'space-1' },
                    },
                }}
            />,
        );
        const link = document.querySelector('a[data-activity-relation-link="true"]');
        expect(link).toBeTruthy();
        expect(link?.getAttribute('href')).toBe('/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-1');
        expect(link?.getAttribute('target')).toBe('_blank');
        expect(link?.getAttribute('rel')).toBe('noopener noreferrer');
        expect(link?.textContent).toContain('前端实现');
    });

    it('renders member add chips from user display tokens', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_member_added',
                    detail: {
                        sentence: { template: 'append', verb: '将', connector: '添加为PMO' },
                        changes: [
                            { field: 'members', label: 'PMO', newDisplay: { type: 'user', display: '张三', user: { id: 'u-a', name: '张三', avatarUrl: 'https://a' } } },
                            { field: 'members', label: 'PMO', newDisplay: { type: 'user', display: '李四', user: { id: 'u-b', name: '李四', avatarUrl: 'https://b' } } },
                        ],
                    },
                }}
            />,
        );
        expect(screen.getByText('将')).toBeTruthy();
        expect(screen.getAllByText('张三').length).toBeGreaterThan(0);
        expect(screen.getAllByText('李四').length).toBeGreaterThan(0);
        expect(screen.getByText('添加为PMO')).toBeTruthy();
        const memberName = screen.getAllByText('张三')[0];
        const userItem = memberName.parentElement;
        const chip = userItem?.parentElement;
        expect(chip?.parentElement?.className ?? '').toContain('flex-wrap');
    });

    it('renders role add/remove from sentence plus display token chips', () => {
        const { rerender } = render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_role_added',
                    detail: {
                        sentence: { template: 'append', verb: '新增了' },
                        changes: [
                            { field: 'role', label: '角色', newDisplay: { type: 'text', display: 'UI角色' } },
                        ],
                    },
                }}
            />,
        );
        expect(screen.getByText('新增了')).toBeTruthy();
        expect(screen.getByText('UI角色')).toBeTruthy();

        rerender(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_role_removed',
                    detail: {
                        sentence: { template: 'append', verb: '移除了' },
                        changes: [
                            { field: 'role', label: '角色', newDisplay: { type: 'text', display: 'UI角色' } },
                        ],
                    },
                }}
            />,
        );
        expect(screen.getByText('移除了')).toBeTruthy();
        expect(screen.getByText('UI角色')).toBeTruthy();
    });

    it('renders member replacement as from-to user chips', () => {
        render(
            <ActivitySystemEventLine
                item={{
                    ...baseItem,
                    eventType: 'requirement_member_changed',
                    detail: {
                        sentence: { template: 'from_to', verb: '从', connector: '变更为' },
                        changes: [{
                            field: 'members',
                            label: 'DEV',
                            oldDisplay: { type: 'user', display: '张三', user: { id: 'u-a', name: '张三' } },
                            newDisplay: { type: 'user', display: '李四', user: { id: 'u-b', name: '李四' } },
                        }],
                    },
                }}
            />,
        );
        expect(screen.getByText('从')).toBeTruthy();
        expect(screen.queryByText('将 DEV 从')).toBeNull();
        expect(screen.getAllByText('张三').length).toBeGreaterThan(0);
        expect(screen.getAllByText('李四').length).toBeGreaterThan(0);
        expect(screen.getByText('变更为')).toBeTruthy();
    });
});

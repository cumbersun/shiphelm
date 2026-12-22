import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { WorkbenchMention } from '@/api/workbenchApi';
import { WorkbenchMessages } from './WorkbenchMessages';
import { ABEE_AVATAR_URL } from '@/components/activity/abeeAvatar';

const mention: WorkbenchMention = {
    id: 'comment-1',
    objectType: 'requirement',
    objectId: 'requirement-1',
    objectTitle: '支付能力升级',
    requirementId: 'requirement-1',
    requirementTitle: '支付能力升级',
    author: { id: 'user-1', name: 'Black' },
    type: 'mention',
    content: '请确认本次方案是否可以进入开发。',
    at: '2026-08-24T07:35:00Z',
    read: false,
    contextLabel: '交易中台',
};

afterEach(() => vi.useRealTimers());

describe('WorkbenchMessages', () => {
    it.each([
        ['RED', true, '需要行动-需立即处理'],
        ['YELLOW', true, '需要行动'],
        ['GREEN', false, '暂不需要行动'],
    ] as const)('renders structured %s Abee messages with all judgment rows', (urgency, actionRequired, status) => {
        const onOpen = vi.fn();
        const abee = {
            ...mention,
            id: 'abee-rich', objectType: 'task' as const, objectId: 'task-owned',
            author: { id: 'abee', name: 'Abee' },
            content: '不应重复展示的原始摘要',
            origin: { type: 'task_progress_comment', refId: 'result-1' },
            taskProgressHandlerName: '张三',
            taskProgress: {
                resultId: 'result-1', resultType: 'ACTION_REQUIRED', urgency,
                nextHandlerUserId: 'handler-1', actionRequired, actionCode: 'START',
                actionText: '今天开始处理任务', reasonText: '计划开始日已到，当前仍处于待处理状态。',
                evidenceCommentIds: [], evaluatedAt: '2026-09-11T02:32:00Z', aiPluginStatus: 'SUCCESS',
            },
        };
        render(<WorkbenchMessages mentions={[abee]} loading={false} onOpen={onOpen} />);
        expect(screen.getByText(status)).toBeTruthy();
        for (const label of ['下一步处理人', '待处理动作', '判断依据', '引用来源', '判断时间']) {
            expect(screen.getByText(label)).toBeTruthy();
        }
        expect(screen.getByText('张三')).toBeTruthy();
        expect(screen.getByText(abee.taskProgress.actionText)).toBeTruthy();
        expect(screen.getByText(abee.taskProgress.reasonText)).toBeTruthy();
        expect(screen.getByText('任务排期与任务状态')).toBeTruthy();
        expect(screen.queryByText(abee.content)).toBeNull();
        expect(screen.queryByLabelText('Abee建议是否准确？')).toBeNull();
        expect(document.querySelector('img')?.getAttribute('src')).toBe(ABEE_AVATAR_URL);
        fireEvent.click(screen.getByRole('button', { name: /Abee/ }));
        expect(onOpen).toHaveBeenCalledWith(abee);
    });

    it('renders and opens a Bug Abee progress comment without an explicit mention', () => {
        const onOpen = vi.fn();
        const abee: WorkbenchMention = {
            ...mention, id: 'bug-comment', objectType: 'bug', objectId: 'bug-1',
            objectTitle: '登录失败', author: { id: 'abee', name: 'Abee' },
            origin: { type: 'bug_progress', refId: 'intent-1' },
            bugProgressHandlerName: '张三、李四',
            bugProgress: {
                resultId: 'result-1', resultType: 'ACTION_REQUIRED', urgency: 'RED',
                nextHandlerUserIds: ['user-1', 'user-2'], actionRequired: true,
                actionCode: 'FIX', actionText: '请修复缺陷', reasonText: '已超过修复时限',
                actionParams: {}, sources: {}, evaluatedAt: '2026-11-03T02:00:00Z',
            },
        };
        render(<WorkbenchMessages mentions={[abee]} loading={false} activeCommentId={abee.id} onOpen={onOpen} />);
        expect(screen.getByTestId('bug-progress-comment')).toBeTruthy();
        expect(screen.getByText('BUG评论')).toBeTruthy();
        expect(screen.getByText('张三、李四')).toBeTruthy();
        expect(screen.getByText('请修复缺陷')).toBeTruthy();
        expect(screen.getByText('已超过修复时限')).toBeTruthy();
        expect(screen.getByText('缺陷状态、优先级与处理时限')).toBeTruthy();
        expect(screen.queryByText(abee.content)).toBeNull();
        expect(screen.getByLabelText('未读')).toBeTruthy();
        const row = screen.getByRole('button', { name: /Abee/ });
        expect(row.getAttribute('aria-current')).toBe('true');
        expect(row.className).toContain('min-h-[210px]');
        fireEvent.click(row);
        expect(onOpen).toHaveBeenCalledWith(abee);
    });

    it('opens an Abee task-progress message without requiring mention markup', () => {
        const onOpen = vi.fn();
        const abee = {
            ...mention,
            id: 'abee-progress',
            objectType: 'task' as const,
            objectId: 'task-owned',
            objectTitle: '接口联调',
            author: { id: 'abee', name: 'Abee' },
            content: '请协调接口依赖后继续推进。',
        };
        render(<WorkbenchMessages mentions={[abee]} loading={false} onOpen={onOpen} />);

        expect(screen.getByText('Abee')).toBeTruthy();
        expect(screen.getByText(abee.content)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: /Abee\s*任务评论/ }));
        expect(onOpen).toHaveBeenCalledWith(abee);
    });

    it('centers the empty state in the available message area', () => {
        render(<WorkbenchMessages mentions={[]} loading={false} onOpen={vi.fn()} />);

        const label = screen.getByText('最近 7 天暂无消息');
        expect(label.closest('.flex-1')?.getAttribute('class')).toContain('justify-center');
    });

    it('renders the compact Figma message stream and opens a mention', () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date('2026-08-24T08:00:00Z'));
        const onOpen = vi.fn();

        render(<WorkbenchMessages mentions={[mention]} loading={false} onOpen={onOpen} />);

        const author = screen.getByText('Black');
        expect(author).toBeTruthy();
        expect(author.parentElement?.getAttribute('class')).toContain('!text-[12px]');
        const objectType = screen.getByText('需求评论');
        expect(objectType).toBeTruthy();
        expect(objectType.getAttribute('class')).toContain('--color-text-text-secondary');
        expect(objectType.getAttribute('class')).not.toContain('--color-link-default');
        expect(objectType.getAttribute('class')).not.toContain('rounded');
        expect(objectType.getAttribute('class')).not.toContain('bg-[');
        expect(screen.getByText('交易中台')).toBeTruthy();
        expect(screen.getByText('支付能力升级')).toBeTruthy();
        const requirementPath = screen.getByLabelText('关联需求：交易中台，支付能力升级');
        expect(requirementPath).toBeTruthy();
        expect(requirementPath.getAttribute('class')).toContain('--color-link-default');
        expect(requirementPath.getAttribute('class')).toContain('group-hover:text-[var(--color-link-pressed,#004fd9)]');
        expect(requirementPath.getAttribute('class')).not.toContain('underline');
        expect(requirementPath.querySelector('svg')).toBeTruthy();
        const content = screen.getByText('请确认本次方案是否可以进入开发。');
        expect(content).toBeTruthy();
        expect(content.getAttribute('class')).toContain('!text-[14px]');
        const time = screen.getByText('25分钟前');
        expect(time).toBeTruthy();
        expect(time.tagName).toBe('TIME');
        expect(time.getAttribute('class')).toContain('flex');
        expect(time.getAttribute('class')).toContain('items-center');
        expect(time.getAttribute('class')).toContain('!text-[12px]');
        expect(time.getAttribute('class')).toContain('font-normal');
        expect(time.getAttribute('class')).toContain('!leading-[1.3]');
        expect(time.getAttribute('class')).toContain('--color-text-text-tertiary');
        expect(time.previousElementSibling).toBe(content);
        const unread = screen.getByLabelText('未读');
        expect(unread).toBeTruthy();
        expect(unread.parentElement?.getAttribute('class')).toContain('size-[36px]');

        const messageRow = screen.getByRole('button');
        expect(messageRow.getAttribute('class')).toContain('cursor-pointer');
        expect(messageRow.getAttribute('class')).toContain('h-[90px]');
        expect(messageRow.getAttribute('class')).toContain('gap-3');
        expect(messageRow.getAttribute('class')).toContain('px-2');
        expect(messageRow.getAttribute('class')).toContain('py-3');
        expect(messageRow.getAttribute('class')).toContain('bg-transparent');
        expect(messageRow.getAttribute('class')).not.toContain('rounded');
        expect(messageRow.getAttribute('class')).toContain('hover:bg-[var(--color-bg-secondary,#fafafa)]');
        expect(messageRow.getAttribute('class')).toContain('focus-visible:bg-[var(--color-bg-secondary,#fafafa)]');
        expect(messageRow.getAttribute('class')).not.toContain('hover:shadow');
        expect(messageRow.getAttribute('class')).not.toContain('px-4');
        expect(screen.getByLabelText('待回复消息列表').getAttribute('class')).not.toContain('py-3');
        expect(screen.getByLabelText('待回复消息列表').getAttribute('class')).toContain('w-full');
        expect(screen.getByLabelText('待回复消息列表').getAttribute('class')).not.toContain('-mx-2');
        expect(screen.getByLabelText('待回复消息列表').getAttribute('class')).not.toContain('px-2');
        expect(screen.getByLabelText('待回复消息列表').getAttribute('class')).not.toContain('bg-[');
        expect(screen.getByLabelText('待回复消息列表').getAttribute('class')).not.toContain('gap-');
        expect(messageRow.children[1]?.getAttribute('class')).toContain('flex-col');
        expect(messageRow.children[1]?.getAttribute('class')).toContain('h-[66px]');
        expect(messageRow.getAttribute('class')).toContain('focus-visible:shadow');
        fireEvent.click(messageRow);
        expect(onOpen).toHaveBeenCalledWith(mention);
    });

    it('keeps every message accessible by scrolling without mounting the full list', async () => {
        const mentions = Array.from({ length: 30 }, (_, index) => ({
            ...mention,
            id: `comment-${index + 1}`,
            content: `待回复消息 ${index + 1}`,
        }));

        render(<WorkbenchMessages mentions={mentions} loading={false} onOpen={vi.fn()} />);

        const list = screen.getByLabelText('待回复消息列表');
        expect(list.getAttribute('class')).toContain('min-h-0');
        expect(list.getAttribute('class')).toContain('flex-1');
        expect(list.getAttribute('class')).toContain('overflow-y-auto');
        expect(list.getAttribute('class')).toContain('overscroll-contain');
        expect(list.getAttribute('class')).toContain('w-full');
        expect(list.getAttribute('class')).not.toContain('-mx-2');
        expect(screen.getAllByRole('button').length).toBeLessThan(20);
        expect(screen.queryByText('待回复消息 30')).toBeNull();
        fireEvent.scroll(list, { target: { scrollTop: 2100 } });
        expect(await screen.findByText('待回复消息 30')).toBeTruthy();
    });

    it('highlights the comment currently opened from the workbench', () => {
        render(
            <WorkbenchMessages
                mentions={[mention]}
                loading={false}
                activeCommentId={mention.id}
                onOpen={vi.fn()}
            />,
        );

        const activeRow = screen.getByRole('button', { current: true });
        expect(activeRow.getAttribute('class')).toContain('bg-[var(--color-bg-secondary,#fafafa)]');
    });

    it('renders mentions as plain blue text with an 8px trailing gap', () => {
        render(
            <WorkbenchMessages
                mentions={[{
                    ...mention,
                    content: '[@Hankin-BE-GateCodrive-PMO](#activity-mention-a25d91cc-ef28-4c05-9be3-31fac2b21274) hello world',
                }]}
                loading={false}
                onOpen={vi.fn()}
            />,
        );

        const mentionChip = document.querySelector('[data-mention-user-id="a25d91cc-ef28-4c05-9be3-31fac2b21274"]');
        expect(mentionChip).toBeTruthy();
        expect(mentionChip?.textContent).toBe('@Hankin-BE-GateCodrive-PMO');
        expect(mentionChip?.querySelector('[role="img"]')).toBeNull();
        expect(mentionChip?.className).toContain('mr-2');
        expect(mentionChip?.className).toContain('--color-link-default');
        expect(mentionChip?.className).not.toContain('rounded');
        expect(screen.getByText('hello world')).toBeTruthy();
        expect(screen.queryByText(/activity-mention-a25d91cc/)).toBeNull();
    });

    it('renders BUG mentions with their real entity identity', () => {
        render(
            <WorkbenchMessages
                mentions={[{
                    ...mention,
                    id: 'bug-comment-1',
                    objectType: 'bug',
                    objectId: 'bug-1',
                    objectTitle: '登录按钮失效',
                    objectNo: 'BUG-1270',
                }]}
                loading={false}
                onOpen={vi.fn()}
            />,
        );

        expect(screen.getByText('BUG评论')).toBeTruthy();
        expect(screen.getByLabelText('关联BUG：交易中台，登录按钮失效')).toBeTruthy();
    });

    it.each([
        ['task', '任务评论', '关联任务：交易中台，联调支付接口'],
        ['project', '项目评论', '关联项目：交易中台'],
        ['feedback', '反馈评论', '关联反馈：交易中台'],
    ] as const)('renders %s mentions with the matching entity label', (objectType, label, ariaLabel) => {
        render(
            <WorkbenchMessages
                mentions={[{
                    ...mention,
                    objectType,
                    objectId: `${objectType}-1`,
                    objectTitle: objectType === 'task' ? '联调支付接口' : '交易中台',
                    contextLabel: objectType === 'task' ? '交易中台' : undefined,
                }]}
                loading={false}
                onOpen={vi.fn()}
            />,
        );

        expect(screen.getByText(label)).toBeTruthy();
        expect(screen.getByLabelText(ariaLabel)).toBeTruthy();
    });
});

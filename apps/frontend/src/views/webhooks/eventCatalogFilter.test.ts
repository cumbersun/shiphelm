import { describe, expect, it } from 'vitest';
import { filterEvents, groupEventsByDomain } from './eventCatalogFilter';
import type { UserWebhookEvent } from '@/api/userWebhookApi';

const events: UserWebhookEvent[] = [
    { type: 'requirement.created', label: '新建了需求', hint: '有人提了一条新需求', domain: '需求', action: '新建' },
    { type: 'requirement.status_changed', label: '需求状态变了', hint: '例如进入测试、被打回', domain: '需求', action: '状态变化' },
    { type: 'bug.created', label: '新提了 Bug', domain: 'Bug', action: '新建' },
];

describe('事件目录的搜索与分组', () => {
    it('空关键词返回全部，顺序不变', () => {
        expect(filterEvents(events, '   ').map((e) => e.type)).toEqual(events.map((e) => e.type));
    });

    it('机器名、人话说法、说明、领域、动作都能搜到', () => {
        expect(filterEvents(events, 'status_changed').map((e) => e.type)).toEqual(['requirement.status_changed']);
        expect(filterEvents(events, '新提了').map((e) => e.type)).toEqual(['bug.created']);
        expect(filterEvents(events, '被打回').map((e) => e.type)).toEqual(['requirement.status_changed']);
        expect(filterEvents(events, 'Bug').map((e) => e.type)).toEqual(['bug.created']);
        expect(filterEvents(events, '状态变化').map((e) => e.type)).toEqual(['requirement.status_changed']);
    });

    it('搜索不分大小写', () => {
        expect(filterEvents(events, 'REQUIREMENT.CREATED').map((e) => e.type)).toEqual(['requirement.created']);
    });

    it('按领域分组，组内与组间都保持原顺序', () => {
        const groups = groupEventsByDomain(events);
        expect(groups.map((g) => g.domain)).toEqual(['需求', 'Bug']);
        expect(groups[0].events.map((e) => e.type)).toEqual(['requirement.created', 'requirement.status_changed']);
    });
});

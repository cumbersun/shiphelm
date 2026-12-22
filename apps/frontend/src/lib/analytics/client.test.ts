import { WORKBENCH_EVENTS } from './events/workbench';
import { describe, expect, it, vi } from 'vitest';
import { analyticsErrorCode, createAnalyticsClient, sanitizeParams } from './client';

describe('统一采集边界', () => {
    it('仅初始化一次，身份变化只更新配置，退出清空旧身份', () => {
        const collector = vi.fn();
        const client = createAnalyticsClient({ enabled: true, environment: 'test', collector: () => collector });
        client.initialize(); client.initialize();
        expect(collector.mock.calls.filter(([command]) => command === 'init')).toHaveLength(1);
        expect(collector.mock.calls[0][1]).toMatchObject({ app_id: 10000001, autotrack: false, disable_auto_pv: true });
        client.setContext({ user_id: 'user-1', user_key: 'wick-fe', is_login: 'Y' });
        expect(collector).toHaveBeenLastCalledWith('config', { user_unique_id: 'wick-fe' });
        client.track('codrive_task_open', { work_item_id: 'task-1', product: 'gateai', user_id: 'other' });
        expect(collector).toHaveBeenLastCalledWith('beconEvent', 'codrive_task_open', expect.objectContaining({
            user_id: 'user-1', user_key: 'wick-fe', is_login: 'Y', product: 'codrive', environment: 'test', work_item_id: 'task-1',
        }));
        client.setContext({ user_key: 'changed-account' });
        expect(collector).toHaveBeenLastCalledWith('config', { user_unique_id: 'changed-account' });
        client.setContext({ user_id: 'user-2', user_key: '' });
        expect(collector).toHaveBeenLastCalledWith('config', { user_unique_id: '' });
        client.setContext({ user_key: 'second-account' });
        expect(collector).toHaveBeenLastCalledWith('config', { user_unique_id: 'second-account' });
        const callsBeforePageChange = collector.mock.calls.length;
        client.setContext({ page_path: '/skills' });
        expect(collector.mock.calls).toHaveLength(callsBeforePageChange);
        client.setContext({ user_id: '', user_key: '', is_login: 'N' });
        expect(collector).toHaveBeenLastCalledWith('config', { user_unique_id: '' });
        client.track('codrive_page_view');
        expect(collector).toHaveBeenLastCalledWith('beconEvent', 'codrive_page_view', expect.objectContaining({ user_id: '', user_key: '' }));
    });
    it('自定义参数完整发送，公共字段不可覆盖，空间可显式指定', () => {
        const collector = vi.fn();
        const client = createAnalyticsClient({ enabled: true, environment: 'test', collector: () => collector });
        client.setContext({ user_id: 'user-1', user_key: 'wick-fe', is_login: 'Y', locale: 'zh-CN', terminal: 'web',
            page_path: '/skills', page_name: '/skills', space_id: 'page-space' });
        client.initialize();
        expect(collector).toHaveBeenCalledWith('config', { user_unique_id: 'wick-fe' });
        client.track('codrive_custom_click', {
            key: 'value', page: 'home', custom_count: 0, custom_enabled: false,
            product: 'other', environment: 'production', user_id: 'other', user_key: 'spoofed', is_login: 'N',
            locale: 'en', terminal: 'desktop', page_path: '/spoofed', page_name: 'spoofed',
            space_id: 'object-space',
        });
        expect(collector).toHaveBeenLastCalledWith('beconEvent', 'codrive_custom_click', {
            key: 'value', page: 'home', custom_count: 0, custom_enabled: false,
            product: 'codrive', environment: 'test', user_id: 'user-1', user_key: 'wick-fe', is_login: 'Y',
            locale: 'zh-CN', terminal: 'web', page_path: '/skills', page_name: '/skills', space_id: 'object-space',
        });
    });
    it('筛选明细由 SDK 合并发送，保留关联字段和统一身份', () => {
        const collector = vi.fn();
        const client = createAnalyticsClient({ enabled: true, environment: 'test', collector: () => collector });
        client.setContext({ user_id: 'member' });
        client.initialize();
        client.track('codrive_query_apply_field', { user_id: 'invalid', apply_id: 'apply-1', field_key: 'status' });
        expect(collector).toHaveBeenLastCalledWith('codrive_query_apply_field', expect.objectContaining({
            user_id: 'member', apply_id: 'apply-1', field_key: 'status', product: 'codrive',
        }));
    });
    it('关闭真实采集时仅调试，不触发 SDK', () => {
        const collector = vi.fn(), debug = vi.fn();
        const client = createAnalyticsClient({ enabled: false, environment: 'development', collector: () => collector, debug });
        client.initialize(); client.track('codrive_page_view');
        expect(collector).not.toHaveBeenCalled(); expect(debug).toHaveBeenCalledOnce();
    });
    it('脚本失败、SDK 抛异常均不影响业务', () => {
        const collector = vi.fn(() => { throw new Error('采集不可用'); });
        const client = createAnalyticsClient({ enabled: true, environment: 'test', collector: () => collector });
        expect(() => { client.initialize(); client.track('codrive_page_view'); }).not.toThrow();
        client.fail(); collector.mockClear(); client.track('codrive_page_view');
        expect(collector).not.toHaveBeenCalled();
    });
    it('过滤不支持的参数值与非法事件', () => {
        expect(sanitizeParams({ status: 'completed', duration_ms: 23, text_len: 100,
            source: 'https://example.com?token=secret', target: 'a@example.com',
            result: { body: '正文' }, error_code: 'x'.repeat(201), event_count: NaN,
        })).toEqual({ status: 'completed', duration_ms: 23, text_len: 100 });
        const debug = vi.fn();
        const client = createAnalyticsClient({ enabled: false, environment: 'test', collector: () => undefined, debug });
        client.track('gr_page_view'); expect(debug).not.toHaveBeenCalled();
        expect(analyticsErrorCode({ apiCode: 'NO_PERMISSION' })).toBe('NO_PERMISSION');
        expect(analyticsErrorCode(new Error('私人消息'))).toBe('REQUEST_FAILED');
    });
});


it('keeps the board count object only for board exposure and only accepts fixed numeric lanes', () => {
    const collector = vi.fn();
    const client = createAnalyticsClient({ enabled: true, environment: 'test', collector: () => collector });
    client.initialize();
    client.track(WORKBENCH_EVENTS.BOARD_EXPOSE, { lane_counts: { pending: 0, in_progress: 42, pending_review: -1, completed: 1.2, body: 'private', nested: { text: 'private' } }, active_filter: 'all' });
    expect(collector).toHaveBeenLastCalledWith('beconEvent', WORKBENCH_EVENTS.BOARD_EXPOSE, expect.objectContaining({ lane_counts: { pending: 0, in_progress: 42, pending_review: 0, completed: 0 }, active_filter: 'all' }));
    client.track('codrive_other_event', { lane_counts: { pending: 1 } });
    expect(collector.mock.calls[collector.mock.calls.length - 1]?.[2]).not.toHaveProperty('lane_counts');
});

it('allows explicitly requested title text without weakening unrelated value filters', () => {
    const collector = vi.fn();
    const client = createAnalyticsClient({ enabled: true, environment: 'test', collector: () => collector });
    client.initialize();
    client.track(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, { req_title: '如何处理 @Abee 的问题？', content: { text: 'private' }, user_id: 'spoof' });
    expect(collector.mock.calls[collector.mock.calls.length - 1]?.[2]).toMatchObject({ req_title: '如何处理 @Abee 的问题？', user_id: '' });
    expect(collector.mock.calls[collector.mock.calls.length - 1]?.[2]).not.toHaveProperty('content');
    client.track(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, { req_title: 'x'.repeat(250) });
    expect((collector.mock.calls[collector.mock.calls.length - 1]?.[2] as { req_title: string }).req_title).toHaveLength(200);
    client.track('codrive_other_event', { req_title: 'secret@example.com' });
    expect(collector.mock.calls[collector.mock.calls.length - 1]?.[2]).not.toHaveProperty('req_title');
});

import { describe, expect, it } from 'vitest';
import { buildLimenAgentSubmitText } from './limenSubmitText';

describe('buildLimenAgentSubmitText', () => {
    it('returns empty string for blank text without files', () => {
        expect(buildLimenAgentSubmitText({ text: '   ' })).toBe('');
    });

    it('allows attachment-only submissions via uploaded_files block', () => {
        const text = buildLimenAgentSubmitText({
            text: '   ',
            includeContext: false,
            files: [{
                file_id: 'f-1',
                filename: 'bugs.csv',
                size: 12,
                path: '/tmp/bugs.csv',
                virtual_path: '/mnt/user-data/uploads/bugs.csv',
                extension: '.csv',
                is_current_turn_upload: true,
                is_file_id_consumed: false,
            }],
        });
        expect(text).toContain('<uploaded_files>');
        expect(text).toContain('bugs.csv');
    });

    it('appends page_context when context is provided', () => {
        const text = buildLimenAgentSubmitText({
            text: '帮我看看进度',
            context: {
                pathname: '/project-space/requirements/req-1',
                search: '',
                spaceId: 'space-1',
                spaceName: 'Alpha',
                routeId: 'req-1',
            },
        });
        expect(text).toContain('<page_context>');
        expect(text).toContain('</page_context>');
        expect(text).toContain('帮我看看进度');
        expect(text).toContain('space-1');
        expect(text).toContain('req-1');
    });

    it('skips page_context when includeContext is false', () => {
        const text = buildLimenAgentSubmitText({
            text: '仅正文',
            includeContext: false,
            context: {
                pathname: '/requirements/req-1',
                routeId: 'req-1',
            },
        });
        expect(text).toBe('仅正文');
    });

    it('appends mentions and attachment blocks', () => {
        const text = buildLimenAgentSubmitText({
            text: '指派给 TA',
            includeContext: false,
            mentions: [{ type: 'user', id: 'u-1', user_key: 'alice', label: 'Alice' }],
            files: [{
                file_id: 'f-1',
                filename: 'shot.png',
                size: 12,
                path: '/tmp/shot.png',
                virtual_path: 'shot.png',
                extension: 'png',
                is_current_turn_upload: true,
                is_file_id_consumed: false,
                platform_url: 'https://files.example/shot.png',
            }],
        });
        expect(text).toContain('<mentions>');
        expect(text).toContain('u-1');
        expect(text).toContain('<attachments>');
        expect(text).toContain('https://files.example/shot.png');
        expect(text).toContain('<uploaded_files>');
        expect(text).toContain('shot.png');
    });

    it('allows attachment-only submissions when files are present', () => {
        const text = buildLimenAgentSubmitText({
            text: '   ',
            includeContext: false,
            files: [{
                file_id: 'f-2',
                filename: 'table.xlsx',
                size: 100,
                path: '/tmp/table.xlsx',
                virtual_path: 'table.xlsx',
                extension: '.xlsx',
                is_current_turn_upload: true,
                is_file_id_consumed: false,
            }],
        });
        expect(text).toContain('<uploaded_files>');
        expect(text).toContain('table.xlsx');
    });

    it('appends activity_page_context before activity_thread_context and user text', () => {
        const text = buildLimenAgentSubmitText({
            text: '请总结',
            includeContext: false,
            activityPageContextBlock: '<activity_page_context>{"v":1,"ot":"bug","oid":"b-1","m":[]}</activity_page_context>',
            activityThreadContextBlock: '<activity_thread_context>{"v":1}</activity_thread_context>',
        });
        const pageIndex = text.indexOf('<activity_page_context>');
        const threadIndex = text.indexOf('<activity_thread_context>');
        const textIndex = text.indexOf('请总结');
        expect(pageIndex).toBeGreaterThan(-1);
        expect(threadIndex).toBeGreaterThan(pageIndex);
        expect(textIndex).toBeGreaterThan(threadIndex);
    });

    it('inserts activity_context_rules after activity blocks and before user text', () => {
        const rules = '<activity_context_rules>查询用工具</activity_context_rules>';
        const text = buildLimenAgentSubmitText({
            text: '请总结',
            includeContext: false,
            activityPageContextBlock: '<activity_page_context>{"v":1}</activity_page_context>',
            activityThreadContextBlock: '<activity_thread_context>{"v":1}</activity_thread_context>',
            activityContextRulesBlock: rules,
        });
        const pageIndex = text.indexOf('<activity_page_context>');
        const threadIndex = text.indexOf('<activity_thread_context>');
        const rulesIndex = text.indexOf('<activity_context_rules>');
        const textIndex = text.indexOf('请总结');
        expect(pageIndex).toBeGreaterThan(-1);
        expect(threadIndex).toBeGreaterThan(pageIndex);
        expect(rulesIndex).toBeGreaterThan(threadIndex);
        expect(textIndex).toBeGreaterThan(rulesIndex);
        expect(text).toContain('查询用工具');
    });
});

describe('Abee page reads on the submitted message', () => {
    function context(pathname: string, search = '', snapshot?: import('@/views/codrive-agent/context/pageSnapshot').PageSnapshot) {
        const wire = buildLimenAgentSubmitText({ text: '当前这条', context: { pathname, search, spaceId: 'a', snapshot } });
        return JSON.parse(wire.slice('<page_context>'.length, wire.indexOf('</page_context>')));
    }
    it('follows the top drawer and restores its parent', () => {
        expect(context('/project-space/projects/p', '?requirementId=r&workItemId=w').defaultRead.args).toEqual({ work_item: 'w' });
        expect(context('/project-space/projects/p', '?requirementId=r').defaultRead.args).toEqual({ requirement_id: 'r' });
        expect(context('/project-space/projects/p').defaultRead.args).toEqual({ project: 'p' });
    });
    it('does not send release filters to a nested requirement or use a calendar view as a query view', () => {
        const snapshot = { read: { tool: 'codrive.release.query', args: { mode: 'day', date: '2026-11-26' } } };
        expect(context('/release-dashboard', '', snapshot).defaultRead).toEqual(snapshot.read);
        expect(context('/release-dashboard', '?requirementId=r', snapshot).defaultRead.args).toEqual({ requirement_id: 'r' });
        expect(context('/project-space/resource-calendar/view').viewId).toBeUndefined();
    });
    it('distinguishes selected iteration and review objects', () => {
        expect(context('/project-space/sprints', '', { object: { type: 'iteration', id: 'i' } }).defaultRead.args).toEqual({ id: 'i', include_phases: true });
        expect(context('/test-cases/sets/set', '', { selection: { reviewId: 'rv', caseId: 'case' } }).defaultRead.args)
            .toEqual({ review_id: 'rv', case_id: 'case', view: 'comments' });
    });
    it('reports non-equivalent data sources without guessing an alternative tool', () => {
        for (const path of ['/metrics/tasks', '/creative/topics', '/creative/topics-statistics', '/knowledge-bases']) {
            expect(context(path, '', { read: { unavailable: '口径不同' } }).defaultRead).toEqual({ unavailable: '口径不同' });
        }
    });
});

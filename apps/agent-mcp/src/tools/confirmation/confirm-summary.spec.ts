import { describe, expect, it } from 'vitest';
import { SUMMARY_TEXT_PREVIEW_LIMIT, buildConfirmSummary, formatSummaryValue } from './confirm-summary';

/**
 * 确认卡是写操作前**用户看到的最后一样东西**，2026-09-04 prod 那次 description 漂移
 * 就是靠它兜住的。这个文件此前零覆盖——本身就是个洞。
 *
 * 这里钉的核心原则只有一条：**逐字段列出真正会写入的值**。任何把值糊成
 * 「N 项」「[object Object]」的渲染，都等于把用户正要批准的内容藏起来。
 */
describe('formatSummaryValue', () => {
    it('空串与 null 是"清空"语义，不能渲染成空白', () => {
        expect(formatSummaryValue('')).toBe('清空');
        expect(formatSummaryValue(null)).toBe('清空');
        expect(formatSummaryValue([])).toBe('清空');
    });

    it('字符串数组按顿号连接', () => {
        expect(formatSummaryValue(['a', 'b'])).toBe('a、b');
    });

    it('长文本折叠空白并截断', () => {
        const long = 'x'.repeat(SUMMARY_TEXT_PREVIEW_LIMIT + 20);
        const out = formatSummaryValue(long, true);
        expect(out.endsWith('…')).toBe(true);
        expect(out.length).toBe(SUMMARY_TEXT_PREVIEW_LIMIT + 1);
        expect(formatSummaryValue('a  \n b', true)).toBe('a b');
    });

    /**
     * tag_changes 是 `{operation, name}` 数组，会落到通用分支渲染成「2 项」。
     * 「2 项」在一张让人点"确认"的卡片上等于什么都没说，而且恰好糊在"增量"
     * 这种最容易把方向搞反的字段上——用户分不清是加了还是删了。
     */
    it('增量变更要看得见加了什么、删了什么', () => {
        expect(formatSummaryValue([
            { operation: 'add', name: 'SP26' },
            { operation: 'remove', name: '待排期' },
        ])).toBe('添加 SP26、移除 待排期');
    });

    it('认不出形状的对象数组维持原样，不会误接管 member_changes', () => {
        // member_changes 是 role_key + user_ids，没有 name
        expect(formatSummaryValue([
            { operation: 'add', role_key: 'DEV', user_ids: ['u1'] },
        ])).toBe('1 项');
        expect(formatSummaryValue([{ operation: 'unknown_op', name: 'x' }])).toBe('1 项');
        expect(formatSummaryValue([{ name: 'x' }])).toBe('1 项');
    });
});

describe('buildConfirmSummary', () => {
    it('标签表里没配的字段也要列出来——藏起来的那个正是看不见的风险', () => {
        const summary = buildConfirmSummary(
            '更新需求',
            { title: '新标题', 某个新字段: 'v' },
            [['title', '标题']],
        );
        expect(summary.fields).toEqual([
            { label: '标题', value: '新标题' },
            { label: '某个新字段', value: 'v' },
        ]);
    });

    it('undefined 的字段不出现在卡片上（没传就是不改）', () => {
        const summary = buildConfirmSummary('更新需求', { title: undefined }, [['title', '标题']]);
        expect(summary.fields).toEqual([]);
    });

    it('tag_changes 在真实标签表下渲染成人能读的文案', () => {
        const summary = buildConfirmSummary(
            '更新需求',
            { tag_changes: [{ operation: 'add', name: 'SP26' }] },
            [['tag_changes', '标签变更']],
        );
        expect(summary.fields).toEqual([{ label: '标签变更', value: '添加 SP26' }]);
    });
});

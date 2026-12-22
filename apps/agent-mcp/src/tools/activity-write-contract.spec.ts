import { describe, expect, it } from 'vitest';
import { writeResultMatchesRequest } from './write-result-contract';

// 2026-09-02 真机实测：activity.save 在 writeResultMatchesRequest 里没有 case，
// 落到 default: return false，于是每次写入都返回 DELIVERY_STATUS_UNKNOWN——
// 评论已经落库，模型却报"结果未知"，用户重试就会产生重复评论。
// 这组用例把该 case 的行为钉死，防止再次退回 default。
describe('writeResultMatchesRequest — codrive.activity.save', () => {
    const TOOL = 'codrive.activity.save';
    const target = { type: 'activity', id: 'x' };
    const match = (result: Record<string, unknown>, args: Record<string, unknown>) =>
        writeResultMatchesRequest(TOOL, result, { target, arguments: args });

    it('accepts a new comment created via a REQ-XXXX number', () => {
        expect(match(
            { id: 'c-1', item_type: 'comment', object_type: 'requirement', object_id: 'uuid-2065' },
            { item_type: 'comment', object_type: 'requirement', object_id: 'REQ-2065', content: 'x' },
        )).toBe(true);
    });

    it('accepts a new comment created via a BUG-XXXX number', () => {
        expect(match(
            { id: 'c-1', item_type: 'comment', object_type: 'bug', object_id: 'uuid-bug' },
            { item_type: 'comment', object_type: 'bug', object_id: 'BUG-101', content: 'x' },
        )).toBe(true);
    });

    it('still compares the object id verbatim when the request used a stable id', () => {
        expect(match(
            { id: 'c-1', item_type: 'comment', object_type: 'requirement', object_id: 'uuid-A' },
            { item_type: 'comment', object_type: 'requirement', object_id: 'uuid-A', content: 'x' },
        )).toBe(true);
        // 用编号解析不该成为放弃校验的借口：给了稳定 ID 就必须逐字对上。
        expect(match(
            { id: 'c-1', item_type: 'comment', object_type: 'requirement', object_id: 'uuid-OTHER' },
            { item_type: 'comment', object_type: 'requirement', object_id: 'uuid-A', content: 'x' },
        )).toBe(false);
    });

    it('rejects a response whose item type or object type drifted', () => {
        expect(match(
            { id: 'c-1', item_type: 'topic', object_type: 'requirement', object_id: 'uuid-2065' },
            { item_type: 'comment', object_type: 'requirement', object_id: 'REQ-2065', content: 'x' },
        )).toBe(false);
        expect(match(
            { id: 'c-1', item_type: 'comment', object_type: 'bug', object_id: 'uuid-2065' },
            { item_type: 'comment', object_type: 'requirement', object_id: 'REQ-2065', content: 'x' },
        )).toBe(false);
    });

    it('matches an edit by the requested item id', () => {
        expect(match(
            { id: 'c-1', item_type: 'comment', object_type: 'requirement', object_id: 'uuid-2065' },
            { id: 'c-1', item_type: 'comment', content: 'edited' },
        )).toBe(true);
        expect(match(
            { id: 'c-OTHER', item_type: 'comment', object_type: 'requirement', object_id: 'uuid-2065' },
            { id: 'c-1', item_type: 'comment', content: 'edited' },
        )).toBe(false);
    });

    it('matches a new reply by its parent item id', () => {
        expect(match(
            { id: 'r-1', item_type: 'reply', object_type: 'requirement', object_id: 'uuid-2065', parent_item_id: 'c-1' },
            { item_type: 'reply', parent_item_id: 'c-1', content: 'x' },
        )).toBe(true);
        expect(match(
            { id: 'r-1', item_type: 'reply', object_type: 'requirement', object_id: 'uuid-2065', parent_item_id: 'c-OTHER' },
            { item_type: 'reply', parent_item_id: 'c-1', content: 'x' },
        )).toBe(false);
    });
});

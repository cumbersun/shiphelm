import { describe, expect, it } from 'vitest';
import { entityRefMatches, looksLikeEntityNumber } from './entity-ref';
import { writeResultMatchesRequest } from './write-result-contract';

/**
 * REQ-3774 子需求 A 的 MCP 侧：工作项与产物也有了可读编号（WI-123 / ART-88）。
 *
 * 这里守的是**已经踩过三次的那个坑**：请求侧给的是编号、返回侧给的是稳定 ID，
 * 关联校验直接比字符串必然不等，于是一次**已经落库**的写入被判成"响应与请求不匹配"，
 * 回 DELIVERY_STATUS_UNKNOWN——模型以为失败会重试，产生重复对象。
 * requirement.create 的 project_id、activity.save 的 object_id、node.assign 的
 * requirement_id 都栽在这上面，这次是 work_item.update / delete 与 review.act。
 */
describe('REQ-3774 A：工作项与产物编号', () => {
    it('WI-/ART- 与纯数字都算人类可读编号', () => {
        for (const value of ['WI-123', 'wi-123', 'ART-88', 'art-88', '123']) {
            expect(looksLikeEntityNumber(value), value).toBe(true);
        }
        // 稳定 ID 不能被误判成编号，否则该逐字比对的地方会被放过。
        expect(looksLikeEntityNumber('0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f')).toBe(false);
    });

    it('稳定 ID、完整编号、只给数字三种写法都能对上同一条', () => {
        const id = '0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f';
        for (const requested of [id, 'WI-123', 'wi-123', '123']) {
            expect(entityRefMatches(requested, id, 'WI-123'), requested).toBe(true);
        }
        // 别的编号不能蒙混过关。
        expect(entityRefMatches('WI-124', id, 'WI-123')).toBe(false);
        expect(entityRefMatches('REQ-123', id, 'WI-123')).toBe(false);
    });

    const workItemResult = {
        id: '0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f',
        work_item_id: '0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f',
        no: 'WI-123',
        work_item_no: 'WI-123',
    };

    it.each(['codrive.work_item.update', 'codrive.work_item.delete'])(
        '%s：请求给 WI-123、返回给 uuid，仍算同一条',
        (tool) => {
            expect(writeResultMatchesRequest(tool, workItemResult, {
                target: { type: 'work_item', id: 'WI-123' },
                arguments: { work_item_id: 'WI-123' },
            })).toBe(true);
        },
    );

    it('work_item.update：请求给的是别的工作项编号时必须判为不匹配', () => {
        expect(writeResultMatchesRequest('codrive.work_item.update', workItemResult, {
            target: { type: 'work_item', id: 'WI-999' },
            arguments: { work_item_id: 'WI-999' },
        })).toBe(false);
    });

    it('review.act：请求给 WI-123、返回给 uuid + work_item_no，仍算同一条', () => {
        const result = {
            work_item_id: '0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f',
            work_item_no: 'WI-123',
            action: 'confirm_all',
            status: 'accepted',
        };
        expect(writeResultMatchesRequest('codrive.review.act', result, {
            target: { type: 'work_item', id: 'WI-123' },
            arguments: { work_item_id: 'WI-123', action: 'confirm_all' },
        })).toBe(true);
        // 动作对不上仍要拒——不能因为放开了编号就把别的校验一起松掉。
        expect(writeResultMatchesRequest('codrive.review.act', result, {
            target: { type: 'work_item', id: 'WI-123' },
            arguments: { work_item_id: 'WI-123', action: 'retry' },
        })).toBe(false);
    });

    // 兜底：编号列还没回填时（技术方案 §3.4），返回体里没有 work_item_no。
    // 这时模型只能用稳定 ID 调用，校验照旧按稳定 ID 逐字比对。
    it('返回体没有编号时，按稳定 ID 的校验不受影响', () => {
        const withoutNo = {
            id: '0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f',
            work_item_id: '0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f',
        };
        expect(writeResultMatchesRequest('codrive.work_item.update', withoutNo, {
            target: { type: 'work_item', id: withoutNo.id },
            arguments: { work_item_id: withoutNo.id },
        })).toBe(true);
        expect(writeResultMatchesRequest('codrive.work_item.update', withoutNo, {
            target: { type: 'work_item', id: 'WI-123' },
            arguments: { work_item_id: 'WI-123' },
        })).toBe(false);
    });
});

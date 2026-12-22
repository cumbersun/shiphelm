import { describe, expect, it } from 'vitest';
import { writeResultMatchesRequest } from './write-result-contract';

/**
 * 锁死：契约校验里比对的字段，若在工具 schema 里是**选填**，请求没传时必须放行。
 *
 * 2026-08-30 真机实测的故障：F17 把 requirement 的 project_id 改成选填
 * （留空时服务端落该空间的「无归属」占位项目），但契约校验仍无条件比对
 * 「返回的 project.id == 请求里的 project_id」。请求没传 → 必然不等 →
 * 整个 envelope 被判为不可信、丢弃 → 返回 DELIVERY_STATUS_UNKNOWN。
 *
 * 后果最恶劣的地方：**需求其实已经落库了**，模型却告诉用户
 * 「服务端暂时无法返回最终结果」。用户会以为失败而重试，产生重复需求。
 * 这类"写成功但报告失败"的错误比直接失败危险得多。
 */
describe('写结果契约：选填字段不得在未传时判为不匹配', () => {
    const target = { type: 'requirement', id: 'req-1' };

    it('requirement.create：未传 project_id 时必须放行（服务端落占位项目）', () => {
        const matched = writeResultMatchesRequest(
            'codrive.requirement.create',
            { project: { id: 'placeholder-project-uuid' } },
            { target, arguments: { title: 't', description: 'd' } },
        );
        expect(matched).toBe(true);
    });

    it('requirement.create：传了 project_id 时仍须一致', () => {
        expect(writeResultMatchesRequest(
            'codrive.requirement.create',
            { project: { id: 'proj-1' } },
            { target, arguments: { project_id: 'proj-1' } },
        )).toBe(true);

        expect(writeResultMatchesRequest(
            'codrive.requirement.create',
            { project: { id: 'proj-OTHER' } },
            { target, arguments: { project_id: 'proj-1' } },
        )).toBe(false);
    });

    it('requirement.create：传了 project_id 但返回缺失，必须判为不匹配', () => {
        expect(writeResultMatchesRequest(
            'codrive.requirement.create',
            { project: undefined },
            { target, arguments: { project_id: 'proj-1' } },
        )).toBe(false);
    });
});

import { describe, expect, it } from 'vitest';
import { userContext } from '../../auth/user-context';
import { PendingConfirmationStore } from './pending-confirmation.store';
import { WriteConfirmationService } from './write-confirmation.service';
import { BUG_CREATE_WIRE_TOOL } from '../save-bug.tool';

/**
 * F28 批次收口信号的硬断言。
 *
 * F25 把批量建单改成 subagent 逐条调单条写工具后，后端一次只看得到一条，
 * 于是 20 条建单发了 20 条飞书通知（炸群）。修法是把"这条属于哪一批、是不是最后一条"
 * 从 agent-mcp 透传给后端——判据来自批次票的余量，**不依赖任何提示词约定**。
 *
 * 这个信号错一位，用户要么继续收 N 条通知，要么一条都收不到，所以逐条钉死。
 */

const GRANT_TOOL = BUG_CREATE_WIRE_TOOL;

function service(store = new PendingConfirmationStore()) {
    const config = {
        mcpWriteConfirmSecret: 'test-secret-value',
        mcpWriteConfirmTtlMs: 30 * 60 * 1000,
        get writeConfirmationEnabled() { return this.mcpWriteConfirmSecret !== ''; },
    };
    return new WriteConfirmationService(store, config as never);
}

function asUser<T>(userId: string, run: () => T): T {
    return userContext.run({ userId } as never, run);
}

function claimRow(gate: WriteConfirmationService, token: string, index: number) {
    return asUser('user-1', () => gate.inspectWithBatch({
        tool: GRANT_TOOL,
        args: { title: `第 ${index} 条 Bug` },
        token,
    }));
}

describe('F28 批次收口信号', () => {
    it('批次内每条都带同一个批次号，只有最后一条 final=true', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 3 }))!;

        const finals: boolean[] = [];
        for (let index = 1; index <= 3; index += 1) {
            const outcome = claimRow(gate, grant.token, index);
            expect(outcome.blocked, `第 ${index} 条应放行`).toBeUndefined();
            expect(outcome.batch?.token, `第 ${index} 条的批次号应是批次票本身`).toBe(grant.token);
            finals.push(outcome.batch!.final);
        }

        expect(finals).toEqual([false, false, true]);
    });

    it('单条票（非批次）不带批次信息，行为与改动前一致', () => {
        const gate = service();
        const args = { title: '单独建一条' };
        const first = asUser('user-1', () => gate.inspectWithBatch({ tool: GRANT_TOOL, args }));
        const token = (first.blocked?.error?.details as { confirm_token: string }).confirm_token;

        const outcome = asUser('user-1', () => gate.inspectWithBatch({ tool: GRANT_TOOL, args, token }));
        expect(outcome.blocked).toBeUndefined();
        expect(outcome.batch).toBeUndefined();
    });

    it('门禁未启用时也不带批次信息', () => {
        const gate = new WriteConfirmationService(new PendingConfirmationStore());
        const outcome = asUser('user-1', () => gate.inspectWithBatch({ tool: GRANT_TOOL, args: { title: 'x' } }));
        expect(outcome.blocked).toBeUndefined();
        expect(outcome.batch).toBeUndefined();
    });

    it('被拒的那次不产生批次信息（票用尽后多出来的那条不能混进汇总）', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 1 }))!;
        expect(claimRow(gate, grant.token, 1).batch?.final).toBe(true);

        const extra = claimRow(gate, grant.token, 2);
        expect(extra.blocked?.error?.code).toBe('CONFIRM_BATCH_EXHAUSTED');
        expect(extra.batch).toBeUndefined();
    });

    it('inspect 的老契约不变：放行返回 undefined', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 1 }))!;
        expect(asUser('user-1', () => gate.inspect({ tool: GRANT_TOOL, args: { title: 'x' }, token: grant.token }))).toBeUndefined();
    });
});

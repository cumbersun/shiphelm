import { Injectable } from '@nestjs/common';
import { createHash, randomBytes } from 'node:crypto';

/**
 * 待确认写操作的服务端暂存（T29.1，取代第一版的 HMAC 自包含 token）。
 *
 * 第一版把快照整个签进 token，300 多字符——2026-08-20 实测在 limen 的工具结果链路里
 * 被截断：模型拿不到完整值没法回传，前端确认卡也因为同一段 JSON 被截断而解析失败。
 * 教训：**凭据要经过 LLM 链路，就必须短到截断不了、抄写不错。**
 *
 * 现在改成：快照存进程内，对外只发一个 16 位十六进制短码（64 bit 随机，够猜不中；
 * 16 个字符，够模型一字不差地抄）。验证按存根比对，认领即删（单次使用），TTL 过期自动清理。
 * 对外的字段名、schema、describe 全部不变——只有值变短了，所以升级不需要 limen 同步工具。
 *
 * 状态说明：这是 agent-mcp 里"丢了不影响正确性"的进程内状态——重启丢失只意味着用户要
 * 重新确认一次，不会造成错误写入。多副本部署时短码不跨副本，与此前重放判重是同一档
 * 已知缺口（单副本下成立；扩副本前须补 backend 侧幂等，见 T29 清单 6.3 选项 A）。
 */

export interface PendingConfirmation {
    /** 工具名：确认了建需求的票不能拿去删工作项。 */
    tool: string;
    /** 调用者用户 ID：别人的确认票不能用。 */
    uid: string;
    /**
     * 参数指纹：确认 A 执行 B 会在这里对不上。
     *
     * F25 批次票（`remaining` 有值时）**不校验本字段**——批次票的参数在签发时是整批清单、
     * 核销时是其中一条，指纹必然不同，校验它等于让批次票永远用不了。
     * 批次票的安全边界由 tool + uid + 剩余次数 + TTL 四项共同保证。
     */
    fp: string;
    /** 过期时间（epoch ms）。 */
    exp: number;
    /**
     * F25：剩余可核销次数。**只有批次票才有值**；单条票为 undefined，行为与改造前逐字节一致。
     *
     * 为什么需要它：批量建单时 subagent 逐条调 `bug_save` 写入，而 subagent 没有
     * `ask_user_input`（limen 工具池明确剔除），没法自己向用户要确认。若沿用单条票，
     * 用户建 20 条就要确认 20 次。批次票让"确认一次 → 该批次内 N 次写入放行"成立，
     * 同时用次数上限守住"确认了 N 条就只能写 N 条"这条底线。
     */
    remaining?: number;
    /**
     * REQ-10879 热修：预授权授权记录。**只有预授权票才有值**。
     *
     * 改造前 `confirmation_mode=preauthorized` 是调用方的自我声明，服务端照单放行——
     * 安全复核（2026-11-27）指出这等于让调用方自证已获授权。现在预授权必须先走一次
     * 与普通写完全相同的"出卡→用户确认"，确认的这张票才升级为授权记录，
     * 之后在 用户 + 工具 + 目标范围 + 有效期 + 次数 的边界内免逐次确认。
     */
    grant?: PreauthorizationGrant;
}

export interface PreauthorizationGrant {
    /** 目标范围：授权了改需求 A，不能拿去改需求 B。 */
    scope: string;
    /** false = 待用户确认（此时与单条票一样比对参数指纹）；true = 已确认，可在范围内重复核销。 */
    active: boolean;
    /** 剩余可核销次数（含首次确认执行的那一次）。 */
    remaining: number;
}

export type ClaimFailure =
    | 'not_found'
    | 'already_used'
    | 'expired'
    | 'tool_mismatch'
    | 'user_mismatch'
    | 'params_drifted'
    /** F25：批次票的核销次数已用尽（确认了 N 条就只能写 N 条）。 */
    | 'batch_exhausted'
    /** 预授权：目标超出了用户确认时的范围。 */
    | 'grant_scope_mismatch'
    /** 预授权：授权次数已用尽。 */
    | 'grant_exhausted'
    /** 预授权：授权已被用户撤销。 */
    | 'grant_revoked'
    /** 预授权模式拿来的不是预授权票（普通确认票/批次票不能当授权记录用）。 */
    | 'not_a_grant'
    /** 已生效的授权记录只能在预授权模式下使用。 */
    | 'grant_requires_preauthorized_mode';
/**
 * 认领成功时，若这张票是**批次票**，一并带回批次归属：
 * `token` 就是批次票本身（backend 用它把同一批的写入串起来），
 * `final` 表示本次核销之后余量已归零——也就是"这是整批的最后一条"。
 * F28 靠这两个字段让 backend 把逐条飞书通知压成整批一条汇总，不依赖任何提示词约定。
 */
export interface ClaimBatchInfo {
    token: string;
    final: boolean;
}

export type ClaimResult = { ok: true; batch?: ClaimBatchInfo } | { ok: false; reason: ClaimFailure };

export type RevokeResult = 'revoked' | 'not_a_grant' | 'user_mismatch';

/** 认领时的期望值。`preauthorized` + `scope` 只在预授权模式下由门禁传入。 */
export interface ClaimExpectation {
    tool: string;
    uid: string;
    fp: string;
    now: number;
    preauthorized?: boolean;
    scope?: string;
}

/**
 * 参数指纹。键顺序无关（对象按 key 排序后序列化）——模型把同样的参数换个顺序重发
 * 不算漂移；任何一个值变了都会变指纹。取 32 位十六进制足够（指纹只存服务端，不过链路）。
 */
export function fingerprintArguments(args: unknown): string {
    return createHash('sha256').update(canonicalJson(args)).digest('hex').slice(0, 32);
}

function canonicalJson(value: unknown): string {
    if (value === null || typeof value !== 'object') return JSON.stringify(value ?? null);
    if (Array.isArray(value)) return `[${value.map(canonicalJson).join(',')}]`;
    const entries = Object.entries(value as Record<string, unknown>)
        .filter(([, item]) => item !== undefined)
        .sort(([left], [right]) => (left < right ? -1 : left > right ? 1 : 0));
    return `{${entries.map(([key, item]) => `${JSON.stringify(key)}:${canonicalJson(item)}`).join(',')}}`;
}

@Injectable()
export class PendingConfirmationStore {
    /** 短码 → 待确认快照。 */
    private readonly pending = new Map<string, PendingConfirmation>();
    /** 已用过的短码 → 原票过期时间。留着是为了把"重复提交"与"票不存在"区分开报错。 */
    private readonly used = new Map<string, number>();
    /** 已撤销的授权短码 → 原票过期时间。留着是为了答"授权已撤销"而不是笼统的"票不存在"。 */
    private readonly revoked = new Map<string, number>();
    /** 上限兜底，防异常流量吃内存；超了先扫过期，仍超丢最早的。 */
    private static readonly MAX_ENTRIES = 10_000;

    issue(entry: PendingConfirmation): string {
        this.sweep(Date.now());
        if (this.pending.size >= PendingConfirmationStore.MAX_ENTRIES) {
            const oldest = this.pending.keys().next();
            if (!oldest.done) this.pending.delete(oldest.value);
        }
        const id = randomBytes(8).toString('hex');
        this.pending.set(id, entry);
        return id;
    }

    /**
     * 认领一张票。校验全部通过才删（单次使用）；校验失败**不删**——
     * 参数漂移的那次被拒后，用户仍能用原参数把同一张票用掉，不用重新确认一遍。
     *
     * 批次票（`remaining` 有值）的差异只有两点：**不比对参数指纹**（每条参数天然不同），
     * 以及**核销 N 次才作废**。tool / uid / 过期三项一视同仁，一样拦得住。
     */
    claim(id: string, expected: ClaimExpectation): ClaimResult {
        // 这里不做全表清扫：清扫会把刚过期的票直接删掉，让"过期"退化成"不存在"，
        // 用户看到的错误就从"请重新确认"变成"票无效"。过期票由下面显式判并给准确文案；
        // 兜底清理由 issue() 的 sweep 承担。
        if (this.used.has(id)) return { ok: false, reason: 'already_used' };
        if (this.revoked.has(id)) return { ok: false, reason: 'grant_revoked' };
        const entry = this.pending.get(id);
        if (!entry) return { ok: false, reason: 'not_found' };
        if (entry.exp <= expected.now) {
            this.pending.delete(id);
            return { ok: false, reason: 'expired' };
        }
        if (entry.tool !== expected.tool) return { ok: false, reason: 'tool_mismatch' };
        if (entry.uid !== expected.uid) return { ok: false, reason: 'user_mismatch' };

        if (entry.grant) return this.claimGrant(id, entry, entry.grant, expected);
        // 普通确认票/批次票不是授权记录：预授权模式不能借它们绕过"先由用户确认授权范围"。
        if (expected.preauthorized) return { ok: false, reason: 'not_a_grant' };

        if (entry.remaining !== undefined) {
            // 用尽的批次票**留在 pending 里**（不搬进 used），为的是继续答"这批已经建完了"
            // 而不是笼统的"票已用过"——模型据此知道该停手，而不是去重开一张票接着建。
            // 它会由 TTL 到期时被 sweep 清掉，不比 used 多占内存。
            if (entry.remaining <= 0) return { ok: false, reason: 'batch_exhausted' };
            entry.remaining -= 1;
            return { ok: true, batch: { token: id, final: entry.remaining <= 0 } };
        }

        if (entry.fp !== expected.fp) return { ok: false, reason: 'params_drifted' };
        this.pending.delete(id);
        this.used.set(id, entry.exp);
        return { ok: true };
    }

    /**
     * 预授权票的认领。三种情形：
     * 1. 待确认 + 预授权模式：比对参数指纹（用户确认的就是这一组参数），通过后升级为授权记录并核销一次；
     * 2. 已生效 + 预授权模式：比对目标范围与剩余次数，不比对指纹（同一目标的后续写入参数天然不同）；
     * 3. 待确认 + 非预授权模式：用户确实确认过这组参数，按单条票执行一次，**不产生授权记录**。
     * 已生效的授权脱离预授权模式使用一律拒绝——授权记录不能悄悄变成一张通用票。
     */
    private claimGrant(id: string, entry: PendingConfirmation, grant: PreauthorizationGrant, expected: ClaimExpectation): ClaimResult {
        if (!expected.preauthorized) {
            if (grant.active) return { ok: false, reason: 'grant_requires_preauthorized_mode' };
            if (entry.fp !== expected.fp) return { ok: false, reason: 'params_drifted' };
            this.pending.delete(id);
            this.used.set(id, entry.exp);
            return { ok: true };
        }
        if (!grant.active) {
            if (entry.fp !== expected.fp) return { ok: false, reason: 'params_drifted' };
            if (grant.remaining <= 0) return { ok: false, reason: 'grant_exhausted' };
            grant.active = true;
            grant.remaining -= 1;
            return { ok: true };
        }
        if (grant.scope !== expected.scope) return { ok: false, reason: 'grant_scope_mismatch' };
        // 用尽的授权与批次票一样留在 pending 里，继续答"次数已用尽"，由 TTL 到期清掉。
        if (grant.remaining <= 0) return { ok: false, reason: 'grant_exhausted' };
        grant.remaining -= 1;
        return { ok: true };
    }

    /**
     * 撤销一条预授权（待确认或已生效均可）。只有授权人自己能撤；过期的也按撤销处理（结果相同：不再可用）。
     * 不是预授权票则原样不动，交回调用方按普通票处理。
     */
    revoke(id: string, expected: { uid: string }): RevokeResult {
        if (this.revoked.has(id)) return 'revoked';
        const entry = this.pending.get(id);
        if (!entry?.grant) return 'not_a_grant';
        if (entry.uid !== expected.uid) return 'user_mismatch';
        this.pending.delete(id);
        this.revoked.set(id, entry.exp);
        return 'revoked';
    }

    /** 预授权剩余次数，仅供回执与单测查看；票不存在或不是预授权票返回 undefined。 */
    grantRemainingOf(id: string): number | undefined {
        return this.pending.get(id)?.grant?.remaining;
    }

    /** 批次票余量，仅供签发方回执与单测查看；票不存在或非批次票返回 undefined。 */
    remainingOf(id: string): number | undefined {
        return this.pending.get(id)?.remaining;
    }

    private sweep(now: number): void {
        for (const [id, entry] of this.pending) {
            if (entry.exp <= now) this.pending.delete(id);
        }
        for (const [id, exp] of this.used) {
            if (exp <= now) this.used.delete(id);
        }
        for (const [id, exp] of this.revoked) {
            if (exp <= now) this.revoked.delete(id);
        }
    }
}

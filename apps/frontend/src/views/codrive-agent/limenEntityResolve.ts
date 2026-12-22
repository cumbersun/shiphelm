import type { Message } from '@langchain/langgraph-sdk';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import { extractMessageText } from './limenMessageAdapter';

/**
 * F25：按编号回查实体，把批量建单回执里点不动的编号变回可点链接。
 *
 * 背景（2026-09-01 实测）：limenMessageAdapter 的实体池只从**主线程的工具结果**里捞
 * `{id, requirement_no|bug_no, title}` 三元组。批量建单改由 subagent 执行后，
 * `codrive.bug.save` / `codrive.requirement.save` 全在 subagent 里跑，主线程一条工具结果
 * 都没有 → 池子是空的 → 回执里明明写着 REQ-2325/REQ-2326，却一个都点不动。
 * 单条建单走主线程，工具结果在，所以链接正常——这就是「有时候有、有时候没有」的规律。
 *
 * 这是同一个架构位移的第三个受害者（前两个：前端列表不刷新、动态时间线），
 * 参见 useLimenThreadStream 里对 task_tool 的记录。
 *
 * **修法用代码回查，不改提示词、不让模型多调工具**：拿回执文本里出现的编号去后端精确
 * 取一次 id。跳转目标仍然只来自后端返回的稳定 ID，**绝不从模型文本里猜 id**——这条是
 * 实体链接从第一版起就定下的原则（见 limenMessageAdapter scanToolResultEntities 注释）。
 */

/** 一次最多回查多少个编号——与后端 aiSplitCsv 的 50 上限对齐，防止极端输入打爆 SQL。 */
export const ENTITY_RESOLVE_MAX_CODES = 50;

const BUG_CODE_PATTERN = /\bBUG-\d+\b/g;
const REQUIREMENT_CODE_PATTERN = /\bREQ-\d+\b/g;

export interface LimenEntityCodes {
    bugCodes: string[];
    requirementCodes: string[];
}

/**
 * 从 AI 回复文本里抽出提到过的实体编号。只扫 `ai` 消息——用户自己打的编号不代表
 * 本轮创建/查询到了这个实体，拿去回查等于替用户瞎跳转。
 *
 * 去重后按出现顺序返回，整体截到 ENTITY_RESOLVE_MAX_CODES。
 */
export function collectEntityCodes(messages: readonly Message[]): LimenEntityCodes {
    const bugCodes: string[] = [];
    const requirementCodes: string[] = [];
    const seen = new Set<string>();
    const push = (sink: string[], code: string) => {
        if (seen.has(code) || seen.size >= ENTITY_RESOLVE_MAX_CODES) return;
        seen.add(code);
        sink.push(code);
    };
    for (const m of messages) {
        if (m.type !== 'ai') continue;
        const text = extractMessageText(m.content);
        if (!text) continue;
        for (const code of text.match(BUG_CODE_PATTERN) ?? []) push(bugCodes, code);
        for (const code of text.match(REQUIREMENT_CODE_PATTERN) ?? []) push(requirementCodes, code);
    }
    return { bugCodes, requirementCodes };
}

/** 已经在实体池里（主线程工具结果捞到过）的编号不必回查——省一次请求。 */
export function pickCodesToResolve(codes: readonly string[], alreadyKnown: ReadonlySet<string>): string[] {
    return codes.filter(code => !alreadyKnown.has(code));
}

/**
 * 后端返回的一条记录 → 实体列表项。字段名两种风格都认：
 * `/api/bugs` 走 snake_case（bug_no），`/api/query` 的需求走 camelCase（requirementNo）——
 * 2026-09-01 实测确认，不是猜的。取不到稳定 id 或编号就整条丢弃，不生成半残链接。
 */
export function toEntityItem(
    record: Record<string, unknown>,
    type: 'bug' | 'requirement',
): AgentEntityListItem | null {
    const id = typeof record.id === 'string' ? record.id.trim() : '';
    const codeRaw = type === 'bug'
        ? (record.bug_no ?? record.bugNo)
        : (record.requirement_no ?? record.requirementNo);
    const code = typeof codeRaw === 'string' ? codeRaw.trim() : '';
    const titleRaw = record.title ?? record.name;
    const title = typeof titleRaw === 'string' ? titleRaw.trim() : '';
    if (!id || !code || !title) return null;
    return {
        type,
        id,
        title,
        subtitle: code,
        routeKey: type === 'bug' ? 'bug_detail' : 'requirement_detail',
    };
}

/**
 * 把回查结果收敛成 `编号 → 实体` 映射，并**丢掉编号对不上的记录**。
 *
 * 为什么要这一层过滤：Bug 侧走的是 `/api/bugs?keyword=`（模糊搜索，2026-09-01 实测
 * BUG-2503 能精确命中，但它本质仍是 ILIKE，不保证只回一条）。一旦生成指向**错误**
 * 需求/Bug 的链接，比不给链接恶劣得多——用户点进去看到的是别人的单子。
 * 所以这里只认编号严格相等的记录，宁可没链接也不给错链接。
 */
export function indexResolvedEntities(
    records: readonly Record<string, unknown>[],
    type: 'bug' | 'requirement',
    wanted: ReadonlySet<string>,
): Map<string, AgentEntityListItem> {
    const out = new Map<string, AgentEntityListItem>();
    for (const record of records) {
        const item = toEntityItem(record, type);
        if (!item || !item.subtitle || !wanted.has(item.subtitle)) continue;
        if (!out.has(item.subtitle)) out.set(item.subtitle, item);
    }
    return out;
}

import type { Message } from '@langchain/langgraph-sdk';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import { fetchBugs } from '@/api/bugApi';
import { aiQuery } from '@/api/queryApi';
import {
    collectEntityItemsFromMessages,
} from '@/views/codrive-agent/limenMessageAdapter';
import {
    ENTITY_RESOLVE_MAX_CODES,
    indexResolvedEntities,
    pickCodesToResolve,
} from '@/views/codrive-agent/limenEntityResolve';
import { resolveAgentRoute } from '@/views/codrive-agent/navigation/resolveAgentRoute';

const ENTITY_CODE_PATTERN = /\b((?:BUG|REQ)-\d+)\b/g;
const BUG_CODE_PATTERN = /\bBUG-\d+\b/g;
const REQUIREMENT_CODE_PATTERN = /\bREQ-\d+\b/g;

/** 落库比对时剥掉编号 Markdown 链接，避免「带链接/不带链接」各写一条。 */
export function stripEntityMarkdownLinks(text: string): string {
    return text.replace(/\[((?:BUG|REQ)-\d+)\]\([^)]+\)/g, '$1');
}

/**
 * 把正文里已解析到稳定 ID 的 BUG-/REQ- 写成站内 Markdown 链接。
 * 跳过代码块、行内代码、已有链接，避免重复包链或改写代码样例。
 */
export function linkifyEntityCodesInMarkdown(
    text: string,
    entitiesByCode: ReadonlyMap<string, AgentEntityListItem>,
): string {
    if (!text.trim() || entitiesByCode.size === 0) return text;

    const placeholders: string[] = [];
    const protect = (input: string, pattern: RegExp) =>
        input.replace(pattern, (match) => {
            const index = placeholders.length;
            placeholders.push(match);
            return `\u0000${index}\u0000`;
        });

    let work = text;
    work = protect(work, /```[\s\S]*?```/g);
    work = protect(work, /`[^`\n]+`/g);
    work = protect(work, /\[[^\]]*\]\([^)]+\)/g);

    work = work.replace(ENTITY_CODE_PATTERN, (code) => {
        const entity = entitiesByCode.get(code);
        if (!entity) return code;
        const route = resolveAgentRoute({
            routeKey: entity.routeKey,
            target: { type: entity.type, id: entity.id, title: entity.title },
        });
        if (!route.ok) return code;
        return `[${code}](${route.path})`;
    });

    return work.replace(/\u0000(\d+)\u0000/g, (_, index: string) => placeholders[Number(index)] ?? '');
}

function collectCodesFromText(text: string): { bugCodes: string[]; requirementCodes: string[] } {
    const bugCodes: string[] = [];
    const requirementCodes: string[] = [];
    const seen = new Set<string>();
    const push = (sink: string[], code: string) => {
        if (seen.has(code) || seen.size >= ENTITY_RESOLVE_MAX_CODES) return;
        seen.add(code);
        sink.push(code);
    };
    for (const code of text.match(BUG_CODE_PATTERN) ?? []) push(bugCodes, code);
    for (const code of text.match(REQUIREMENT_CODE_PATTERN) ?? []) push(requirementCodes, code);
    return { bugCodes, requirementCodes };
}

/** 工具结果扫不到的编号（如 subagent 建单）按 F25 口径回查补齐，失败静默。 */
async function fillMissingEntityCodes(
    text: string,
    entities: Map<string, AgentEntityListItem>,
    spaceId?: string | null,
): Promise<void> {
    const { bugCodes, requirementCodes } = collectCodesFromText(text);
    const known = new Set(entities.keys());
    const pendingBugs = pickCodesToResolve(bugCodes, known);
    const pendingReqs = pickCodesToResolve(requirementCodes, known);
    if (pendingBugs.length === 0 && pendingReqs.length === 0) return;

    await Promise.all(pendingBugs.slice(0, ENTITY_RESOLVE_MAX_CODES).map(async (code) => {
        try {
            const page = await fetchBugs({
                page: 1,
                pageSize: 5,
                keyword: code,
                spaceId: spaceId ?? undefined,
            });
            for (const [key, item] of indexResolvedEntities(
                (page?.list ?? []) as unknown as Record<string, unknown>[],
                'bug',
                new Set([code]),
            )) {
                if (!entities.has(key)) entities.set(key, item);
            }
        } catch {
            // 静默：回查失败就维持纯文本编号
        }
    }));

    if (pendingReqs.length === 0) return;
    try {
        const result = await aiQuery({
            entity: 'requirements',
            filters: { requirement_no: pendingReqs.join(',') },
            limit: ENTITY_RESOLVE_MAX_CODES,
        });
        for (const [key, item] of indexResolvedEntities(
            result?.items ?? [],
            'requirement',
            new Set(pendingReqs),
        )) {
            if (!entities.has(key)) entities.set(key, item);
        }
    } catch {
        // 同上
    }
}

/**
 * Abee 回复落库前：用本轮工具结果 + 必要时 F25 回查，把正文编号写成可点内链。
 */
export async function buildAbeePersistContentWithEntityLinks(
    text: string,
    messages: readonly Message[] = [],
    spaceId?: string | null,
): Promise<string> {
    const trimmed = text.trim();
    if (!trimmed) return trimmed;
    const entities = collectEntityItemsFromMessages(messages);
    await fillMissingEntityCodes(trimmed, entities, spaceId);
    return linkifyEntityCodesInMarkdown(trimmed, entities);
}

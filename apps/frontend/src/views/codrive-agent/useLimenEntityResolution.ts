import type { Message } from '@langchain/langgraph-sdk';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import { fetchBugs } from '@/api/bugApi';
import { aiQuery } from '@/api/queryApi';
import { collectKnownEntityCodes } from './limenMessageAdapter';
import {
    collectEntityCodes,
    ENTITY_RESOLVE_MAX_CODES,
    indexResolvedEntities,
    pickCodesToResolve,
} from './limenEntityResolve';

/**
 * F25：把回执文本里点不动的编号回查成可点实体。
 *
 * 为什么要这个 hook（2026-09-01 实测）：批量建单改由 subagent 执行后，`bug.save` /
 * `requirement.save` 都在 subagent 里跑，主线程一条建单工具结果都没有，
 * limenMessageAdapter 的实体池是空的 → 回执里的 REQ-2325 / BUG-2503 一个都点不动。
 * 单条建单走主线程有工具结果，链接正常——这就是「有时候有、有时候没有」的规律。
 *
 * 取数路径（都已实测确认，不是猜的）：
 * - Bug：`/api/bugs?keyword=BUG-xxxx` 精确命中（keyword 会匹配 bug_no）。
 * - 需求：`/api/query` 的 **`requirement_no` 过滤**（F25 新增字段；此前 keyword 只匹配
 *   `r.title`，查 REQ-2325 返回 0 条，需求侧根本没有按编号取的入口）。
 *
 * 三条纪律：
 * 1. **只补、不覆盖**：主线程扫到的编号直接跳过，不重复请求（pickCodesToResolve）。
 * 2. **编号对不上的记录一律丢弃**（indexResolvedEntities）——Bug 侧走的是模糊 keyword，
 *    生成指向错误单子的链接比不给链接恶劣得多。
 * 3. **失败静默**：回查只是锦上添花，网络抖动/权限不足时保持"没有链接"的现状即可，
 *    绝不因此弹错误打扰用户。
 */
export function useLimenEntityResolution(
    messages: readonly Message[],
    spaceId: string | null | undefined,
): ReadonlyMap<string, AgentEntityListItem> {
    const [resolved, setResolved] = useState<Map<string, AgentEntityListItem>>(new Map());
    /** 已经查过的编号（含查不到的）——避免对同一个编号反复打请求。 */
    const attemptedRef = useRef<Set<string>>(new Set());
    /**
     * 只在**组件卸载**时置 false。
     *
     * 2026-09-01 实测踩坑：第一版在 effect 的 cleanup 里用局部 `cancelled` 标志丢弃结果，
     * 结果是——AI 流式输出时编号分批出现（先 BUG-2515、再 2513、最后 2514），每次
     * bugKey 变化都重跑 effect，cleanup 就把**上一轮还在飞的请求结果**全丢了；而
     * attemptedRef 已经把那些编号登记成"查过了"，于是永远补不回来。3 条编号最后只有
     * 最后一轮新增的那条拿到了链接。
     *
     * 合并是幂等的、按编号存的，晚到的结果照样正确——所以只在卸载时丢弃。
     */
    const mountedRef = useRef(true);
    useEffect(() => () => { mountedRef.current = false; }, []);

    const { bugCodes, requirementCodes } = useMemo(() => collectEntityCodes(messages), [messages]);
    const knownCodes = useMemo(() => collectKnownEntityCodes(messages), [messages]);

    // 依赖用编号拼成的稳定字符串，而不是数组引用——messages 每次流式更新都会产生新数组，
    // 用引用当依赖会让这个 effect 每帧都重跑。
    const bugKey = bugCodes.join(',');
    const reqKey = requirementCodes.join(',');

    useEffect(() => {
        const attempted = attemptedRef.current;
        const pendingBugs = pickCodesToResolve(bugCodes, knownCodes).filter(c => !attempted.has(c));
        const pendingReqs = pickCodesToResolve(requirementCodes, knownCodes).filter(c => !attempted.has(c));
        if (pendingBugs.length === 0 && pendingReqs.length === 0) return undefined;
        // 立刻登记为"已尝试"，防止 effect 在请求返回前被重复触发打出重复请求。
        pendingBugs.forEach(c => attempted.add(c));
        pendingReqs.forEach(c => attempted.add(c));

        const merge = (found: Map<string, AgentEntityListItem>) => {
            if (!mountedRef.current || found.size === 0) return;
            setResolved(prev => {
                const next = new Map(prev);
                for (const [code, item] of found) next.set(code, item);
                return next;
            });
        };

        void (async () => {
            // Bug 侧一个编号一次请求：/api/bugs 的 keyword 是单值模糊搜索，没有批量入口。
            // 条数受 ENTITY_RESOLVE_MAX_CODES 约束，且同一编号只查一次。
            await Promise.all(pendingBugs.slice(0, ENTITY_RESOLVE_MAX_CODES).map(async (code) => {
                try {
                    const page = await fetchBugs({ page: 1, pageSize: 5, keyword: code, spaceId: spaceId ?? undefined });
                    merge(indexResolvedEntities(
                        (page?.list ?? []) as unknown as Record<string, unknown>[],
                        'bug',
                        new Set([code]),
                    ));
                } catch {
                    // 静默：回查失败就维持"没有链接"，不打扰用户。
                }
            }));
            if (pendingReqs.length > 0) {
                try {
                    const result = await aiQuery({
                        entity: 'requirements',
                        filters: { requirement_no: pendingReqs.join(',') },
                        limit: ENTITY_RESOLVE_MAX_CODES,
                    });
                    merge(indexResolvedEntities(result?.items ?? [], 'requirement', new Set(pendingReqs)));
                } catch {
                    // 同上，静默。
                }
            }
        })();

        return undefined;
        // eslint-disable-next-line react-hooks/exhaustive-deps -- 只跟"提到了哪些编号"走；
        // bugCodes/requirementCodes/knownCodes 每次渲染都是新引用，放进依赖会每帧重跑。
    }, [bugKey, reqKey, spaceId]);

    return resolved;
}

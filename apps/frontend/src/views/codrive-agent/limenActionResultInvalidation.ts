import type { Message } from '@langchain/langgraph-sdk';
import { isWriteConfirmationPending } from '@/utils/limenInterrupt';

type AiToolCall = { id?: string; name: string; args?: Record<string, unknown> };
type ToolResultMessage = Message & { type: 'tool'; tool_call_id: string; status?: 'success' | 'error' };

/**
 * T77：AI 写操作后前端要同步刷新的「域」。
 *
 * 命名按**受影响的页面区域**而不是按工具，因为一个工具往往同时影响多个区域
 * （改工作项状态既动工作项列表，也动需求详情里的节点/卡片状态，还动工作台）。
 * 每个域对应 LimenThreadStreamContext 里的一个失效执行器，域与执行器一一对应，
 * 加新工具时只需要在下面那张表里登记域，不用再去 Context 里翻一长串 invalidate。
 *
 * `requirement-detail` 是本次补的关键一环：master/线上走的旧链路
 * （actionResultInvalidation.ts）写操作成功后会把 `['requirement', <id>]` 整个前缀
 * 失效掉，一次覆盖节点/卡片状态、文档、产物、task-management、成员进度；limen 链路
 * 此前完全没有这个目标，所以 Abee 改完任务状态，需求详情页的节点状态不刷新
 * （实测埋点：建子任务后 /api/work-items 重拉 8 次，cards 接口 0 次）。
 */
export type LimenWriteInvalidationTarget =
    | 'bugs'
    | 'work-items'
    | 'requirement-detail'
    | 'requirements'
    | 'projects'
    | 'workbench';

/**
 * T73（BUG a7d6e5c5）：limen 不是原样下发 MCP 工具名，而是重命名成
 * `mcp__<server_key>__<工具名点号转下划线>`——实测抓到的真名是
 * `mcp__codriver_agent_mcp__codrive_bug_save`，不是 `codrive.bug.save`。
 * 本文件此前全部按点号名匹配，所以线上一条都命中不了：Abee 建单后既不 invalidate
 * `['bugs']` 也不派发 BUG_LIST_REFRESH_EVENT，列表必须手动刷新才出现（手动建单走
 * bugApi mutation，不受影响，所以只有 Abee 这条路径坏）。T68/BUG-1881 两轮修复的
 * 单测清一色用点号名造消息，才会单测绿、线上死——这里补的真名用例就是防这一点。
 *
 * 归一化方向只能是「点号 → 下划线」：`codrive.bug.batch_create` 的 `batch_create`
 * 自身带下划线，反向还原成点号会有歧义。server_key 不写死（是 Limen 侧配置，
 * 改名不该让刷新再次静默失效），用非贪婪匹配吃掉第一个 `__` 边界前的前缀。
 */
export function normalizeLimenToolName(name: string): string {
    return name.replace(/^mcp__.+?__/, '').replace(/^mcp_(?=codrive_)/, '').replace(/\./g, '_');
}

/**
 * T75：此前这里是 BUG_WRITE_TOOL_NAMES / WORK_ITEM_WRITE_TOOL_NAMES 两个分散的 Set，
 * 目标类型也只有 bugs / work-items——写需求、写项目的工具**从来没被登记过**，所以
 * Abee 建需求后需求列表【全部列表】/【我创建的】必须手动点一下才出现。这不是 T73
 * 归一化没修干净，是这张表本身就缺目标。合成一张「工具名 → 目标数组」的表，就是为了
 * 让「加工具时忘了登记刷新目标」这件事在一处就能看出来。
 *
 * 登记口径**对齐手动路径**，不自创：requirementApi.ts 的 invalidateRequirementCollectionQueries
 * 被 13 处 mutation 调用，其中包含 usePatchCardMutation / useCompleteCardMutation /
 * useUpdateTaskStatusMutation——即工作项与节点推进也要刷需求列表（列表里有进度/阶段列），
 * 所以这里 work_item 与 node/stage/gate 类工具同样带上 'requirements'。
 */
const WRITE_TOOL_TARGETS: Record<string, readonly LimenWriteInvalidationTarget[]> = {
    // 改 Bug 会动工作台的「我的工作」（手动路径 useUpdateBugStatusMutation 同样刷 ['workbench','work-items']）。
    'codrive.bug.save': ['bugs', 'workbench'],
    // 工作项状态一动，需求详情里的节点/卡片状态、需求列表的进度列、工作台三处都要跟着变。
    'codrive.work_item.save': ['work-items', 'requirement-detail', 'requirements', 'workbench'],
    'codrive.work_item.delete': ['work-items', 'requirement-detail', 'requirements', 'workbench'],
    // T124：需求成员/角色组变更会激活节点并**自动生成该节点下的工作项**（如加 QC 参与人
    // 自动建测试任务）——节点区吃 ['requirement'] 前缀能刷出来，任务区吃的是
    // ['work-items', query]（TaskManagementPanelV5 → useWorkItemsQuery），此前不在目标里，
    // 实测新任务要关页重开才可见。工作台待办同理跟着变。
    'codrive.requirement.save': ['requirements', 'requirement-detail', 'work-items', 'workbench'],
    // 节点推进会重算卡片状态与任务归属，工作台的待办也随之变化。
    'codrive.node.transition': ['requirement-detail', 'requirements', 'work-items', 'workbench'],
    'codrive.stage.advance': ['requirement-detail', 'requirements', 'work-items', 'workbench'],
    'codrive.gate.pass': ['requirement-detail', 'requirements', 'work-items', 'workbench'],
    /**
     * 2026-09-22 那批新写工具（节点指派 / 协同确认 / 协作群绑定 / 产物上传）上线时这里没跟上，
     * 是 limenInvalidationCoverage 守卫抓到的第五次同坑；两条 batch_create 僵尸登记也是同一次清掉的。
     * 节点指派会改节点负责人并连带工作项经办人，与 node.transition 同一组目标。
     */
    'codrive.node.assign': ['requirement-detail', 'requirements', 'work-items', 'workbench'],
    // 角色协同确认区挂在需求详情，工作台也列待确认项。
    'codrive.review.act': ['requirement-detail', 'workbench'],
    // 协作群绑定显示在需求 / 项目详情。
    'codrive.lark_chat.save': ['requirement-detail', 'projects'],
    // 上传完成这一步才落产物记录，产物区在需求详情；prepare 只铸上传票，不改界面（守卫的 NO_UI_EFFECT）。
    'codrive.artifact.upload.complete': ['requirement-detail'],
    /**
     * REQ-2847：动态区写入（评论/话题/回复）。QC 2026-09-03 实测"Abee 支持评论了，
     * 但要刷新页面才出现"——就是这里漏登记。原先表里挂的是 `codrive.comment.save`，
     * 那个工具已随动态区改造下线，于是一条也命中不了：**僵尸登记 + 新工具未登记**，
     * 与 T73（工具名猜错）、T75（写需求/项目没登记）、F25（subagent 绕过）
     * 是同一个坑的第四次。
     *
     * 目标里带 requirement-detail：动态区面板挂在需求/Bug 详情里，评论发完要当场可见。
     */
    'codrive.activity.save': ['requirement-detail', 'bugs', 'requirements'],
    // 催办会写一条动态并改 Bug 的催办状态。
    'codrive.bug.remind': ['bugs', 'workbench'],
    'codrive.project.save': ['projects'],
    'codrive.project.requirements.link': ['requirements', 'requirement-detail', 'projects'],
    /**
     * F25：批量建单改由 subagent 执行后，**主线程里根本没有 `codrive.bug.save`**——
     * 2026-08-31 抓 test 上那条真实会话（threads/<id>/state，22 条消息）实测：20 条 Bug 全在
     * subagent 内建成，主线程只看到 `read_file` / `bash` / `enum_list` / `batch_grant` /
     * `write_file` / `task_tool`，`codrive_bug_save` 出现 **0 次**。上面那两条 bug 映射
     * 因此一次也命中不了，用户建完 20 条列表纹丝不动，要手动点【我创建的】才看得到。
     *
     * 所以挂在派发工具上。`task_tool` 是 limen 内置工具，名字不带 `mcp__` 前缀
     * （真名取自上面那次实测，不是照 describe 猜的——本文件 T73 就栽在猜名字上）。
     *
     * 目标取写目标全集，不去解析它派了什么：派发话术是自然语言、结果 JSON 形状也可能变，
     * 按内容猜目标正是这个文件反复踩过的坑；而 invalidate 只是让 react-query 重取，
     * 多刷两个集合的代价远小于漏刷一个。将来 subagent 用于非写场景，这里最多多几次查询。
     *
     * 已知窄口径：`task_tool` 的 args 是派发话术，取不到 requirement_id，所以批量建单
     * **不触发需求动态时间线刷新**（下面 ACTIVITY_TARGET_ARG_PATHS 没有它的登记）。
     * 旧的 batch_create 能从 batch_defaults.requirement_id 取到，这一条是相对旧路径的退化；
     * 影响面限于"在需求详情页批量建单后动态区不刷新"，没有为它去解析话术。
     */
    task_tool: ['bugs', 'requirements', 'requirement-detail', 'work-items', 'workbench'],
};

/** subagent 派发工具的规范化名（limen 内置，不带 `mcp__` 前缀）。中断兜底按它判定。 */
export const DISPATCH_TOOL = 'task_tool';

// 键按 normalizeLimenToolName 规范化后建索引，查表前对来料做同样处理（T73）。
const NORMALIZED_WRITE_TOOL_TARGETS: typeof WRITE_TOOL_TARGETS = Object.fromEntries(
    Object.entries(WRITE_TOOL_TARGETS).map(([name, targets]) => [normalizeLimenToolName(name), targets]),
);

/**
 * BUG-1881：线上版本里，Abee 在某个需求/Bug 下建 bug/建子任务/推进节点/发评论后，对应详情页的
 * "动态"时间线立刻能看到最新记录；test 环境不会，要手动刷新。根因与本文件其它 invalidate 同源——
 * 这些写操作走 limen 消息流，碰不到 activityApi.ts 里表单 mutation 才会触发的
 * scheduleActivityTimelineRefresh。这里按工具名取各自 args 里能标识"操作了哪个对象"的字段，
 * 值形如 `${objectType}:${objectId}`（objectType 对齐 activityApi.ts 的 ActivityObjectType）。
 * 不是每个写工具都能在 args 里直接拿到目标 id——`codrive.work_item.save` 更新已有工作项时
 * requirement_id 会被忽略不传（只有创建时必填），这种情况下不刷新该需求动态，是已知的窄口径，
 * 不在本次范围内用额外查询去补（要反查 work_item -> requirement 关系）。
 *
 * `codrive.comment.save` 首次实测才发现的坑：它不用 requirement_id，用的是
 * `entity_type`('bug'|'requirement'|'project') + `entity_id` ——最初按 requirement_id 一刀切
 * 漏了这个工具，评论发布后动态完全不刷新，靠对 REQ-2036 发评论的真实 E2E 复测才抓出来
 * （不是靠读 describe 猜出来的）。
 */
const ACTIVITY_TARGET_ARG_PATHS: Record<string, (args: Record<string, unknown>) => { objectType: string; objectId: unknown } | undefined> = {
    'codrive.bug.save': (args) => ({ objectType: 'requirement', objectId: args.requirement_id }),
    'codrive.work_item.save': (args) => ({ objectType: 'requirement', objectId: args.requirement_id }),
    'codrive.node.transition': (args) => ({ objectType: 'requirement', objectId: args.requirement_id }),
    'codrive.stage.advance': (args) => ({ objectType: 'requirement', objectId: args.requirement_id }),
    'codrive.gate.pass': (args) => ({ objectType: 'requirement', objectId: args.requirement_id }),
    'codrive.node.assign': (args) => ({ objectType: 'requirement', objectId: args.requirement_id }),
    'codrive.requirement.save': (args) => ({ objectType: 'requirement', objectId: args.id }),
    /**
     * REQ-2847：取代已下线的 `codrive.comment.save`。入参形状也跟着变了——
     * 旧工具是 entity_type/entity_id，动态区用的是 object_type/object_id，
     * 并且新增了"回复"这种只给 parent_item_id、不给 object_* 的写法。
     *
     * object_id 还可能是 REQ-XXXX / BUG-XXXX / 纯数字（后端接受编号），
     * 而 activityApi 的 queryKey 用的是稳定 ID——编号形态刷不中，属已知窄口径：
     * 宁可多刷一次集合（上面 WRITE_TOOL_TARGETS 里 requirement-detail 会兜住），
     * 也不在这里为它反查一次 ID。
     */
    'codrive.activity.save': (args) => {
        const objectType = typeof args.object_type === 'string' ? args.object_type : '';
        // 回复只带 parent_item_id，取不到对象；交给上面的集合级 invalidate 兜底。
        if (!objectType || args.object_id === undefined) return undefined;
        return { objectType, objectId: args.object_id };
    },
};

/**
 * REQ-2847 发布后回归：写动态区成功但**精确失效打不中**时的兜底标记。
 *
 * 实测 Abee 调 `codrive.activity.save` 传的 `object_id` 是编号（`REQ-2382`），
 * 而 activityApi 的 queryKey 用稳定 UUID——上面 ACTIVITY_TARGET_ARG_PATHS 拼出来的
 * `requirement:REQ-2382` 永远匹配不到 `['activity-timeline','requirement','0e8831ea-…']`。
 *
 * 原先的注释假设"WRITE_TOOL_TARGETS 里的 requirement-detail 会兜住"是错的：
 * 那是另一组完全不同的 query key，兜不住。所以这里改为显式发一个整组刷新信号，
 * 由调用方走 scheduleAllActivityTimelinesRefresh。精确键仍然照发——
 * 它额外负责 `['comments', type, id]` 那套 key，整组刷新覆盖不到。
 */
export const ACTIVITY_REFRESH_ALL_KEY = '*';

/** 会改动动态区的写工具：只要成功执行，就无条件发一次整组刷新信号。 */
const ACTIVITY_WRITE_TOOLS: ReadonlySet<string> = new Set(
    ['codrive.activity.save'].map((name) => normalizeLimenToolName(name)),
);

// 键统一按 normalizeLimenToolName 规范化后建索引，查表前对来料做同样处理（T73）。
const NORMALIZED_ACTIVITY_TARGET_ARG_PATHS: typeof ACTIVITY_TARGET_ARG_PATHS = Object.fromEntries(
    Object.entries(ACTIVITY_TARGET_ARG_PATHS).map(([name, read]) => [normalizeLimenToolName(name), read]),
);

function extractActivityRefreshKey(name: string, args: Record<string, unknown> | undefined): string | undefined {
    if (!args) return undefined;
    const target = NORMALIZED_ACTIVITY_TARGET_ARG_PATHS[normalizeLimenToolName(name)]?.(args);
    if (!target || typeof target.objectType !== 'string' || typeof target.objectId !== 'string' || !target.objectId) {
        return undefined;
    }
    return `${target.objectType}:${target.objectId}`;
}

function isGenuineWriteSuccess(result: ToolResultMessage | undefined): boolean {
    if (!result || result.status === 'error') return false;
    // T29 门禁：CONFIRM_REQUIRED 占位结果什么都没写，只是在等用户确认，不能当成写成功。
    return !isWriteConfirmationPending((result as { content?: unknown }).content);
}

/**
 * QC 2026-08-24 实测：Abee（limen 链路）建 Bug / 建工作项（子任务）成功后，页面/当前节点
 * 不刷新，要手动刷新才能看到新数据。旧的非 limen 链路有 actionResultInvalidation.ts 做这件
 * 事，但 limen 开启后走的是完全不同的消息流（tool_calls/tool 消息），旧文件不会被触发
 * （见 useAgentStream.ts，limen 开启时这条路径是死代码）。
 *
 * 这里是纯函数：只扫描消息、判定"新出现的、真正写成功"的工具调用，返回需要 invalidate 的
 * 目标集合，不直接碰 queryClient——落地由 LimenThreadStreamContext.tsx 里的 effect 负责，
 * 那边才拿得到真实 QueryClient（并复用 bugApi.ts 的 invalidateBugCollectionQueries，不重复
 * 维护一份 query key 列表）。
 *
 * `processedToolCallIds` 由调用方持有并原地写入——同一个 tool_call_id 只判定一次，避免
 * 消息数组随对话增长时反复重新扫描已经处理过的调用。
 */
/**
 * F25：派发未收口期间要定时重取的域。
 *
 * 2026-09-01 实测根因：原来只在「派发工具首次出现」时失效一次，而那一刻 subagent
 * **一条数据都还没建**（实测数据在 11 秒～8 分钟后才陆续落库）；失效一次之后
 * `dispatch-pending:` 记了账不再触发，且 P-1 期间 subagent 的写入不产生任何主线程消息，
 * 驱动 effect 的 `messages` 也就不再变化 → 列表从此再不刷新。
 * 这正是「有时候刷新、有时候不刷新」的真凶：昨天碰巧赶上时序，今天两轮都没赶上。
 */
export const DISPATCH_REFRESH_TARGETS: readonly LimenWriteInvalidationTarget[] =
    NORMALIZED_WRITE_TOOL_TARGETS[DISPATCH_TOOL] ?? [];

export function collectLimenWriteInvalidationTargets(
    messages: readonly Message[],
    processedToolCallIds: Set<string>,
    // 按引用累加，与 processedToolCallIds 同一种"调用方持有、这里原地写入"的既有写法——
    // 值形如 `${objectType}:${objectId}`，调用方逐个拆开触发 scheduleActivityTimelineRefresh（BUG-1881）。
    activityRefreshKeys?: Set<string>,
): Set<LimenWriteInvalidationTarget> {
    const targets = new Set<LimenWriteInvalidationTarget>();

    const toolResultById = new Map<string, ToolResultMessage>();
    for (const m of messages) {
        if (m.type === 'tool') {
            const tm = m as ToolResultMessage;
            if (tm.tool_call_id) toolResultById.set(tm.tool_call_id, tm);
        }
    }

    for (const m of messages) {
        if (m.type !== 'ai') continue;
        const toolCalls = (m as { tool_calls?: AiToolCall[] }).tool_calls ?? [];
        for (const tc of toolCalls) {
            if (!tc.id || processedToolCallIds.has(tc.id)) continue;
            const result = toolResultById.get(tc.id);
            if (!result) {
                /**
                 * F25 / P-1 兜底：`task_tool` 有调用却**没有结果消息**，说明 run 被 `interrupted`
                 * ——2026-09-01 回归实测 7 次批量中断 4 次（约 57%）。
                 *
                 * 关键事实：**这种情况下 subagent 在服务端其实已经把数据建完了**（4 次中断里
                 * 3 次数据 100% 落库，唯一为 0 的那次是另一个原因——确认票漂移）。
                 * 原来的 `continue` 让列表一条都不刷，用户既看到「内部错误」又看不到已建的数据，
                 * 只能手动刷新，体验上等同于 P0 事故。
                 *
                 * 所以派发工具即使拿不到结果也刷一次：invalidate 只是让 react-query 重取，
                 * 多刷一次的代价远小于漏刷。用 `dispatch-pending:` 前缀单独记账，
                 * 避免每次消息更新都重复触发；结果真到了以后，正常路径还会按成败再判一次。
                 */
                if (normalizeLimenToolName(tc.name) === DISPATCH_TOOL) {
                    const pendingKey = `dispatch-pending:${tc.id}`;
                    if (!processedToolCallIds.has(pendingKey)) {
                        processedToolCallIds.add(pendingKey);
                        for (const target of NORMALIZED_WRITE_TOOL_TARGETS[DISPATCH_TOOL] ?? []) {
                            targets.add(target);
                        }
                    }
                }
                continue; // 其余工具：还没跑完，下次消息更新再判一次
            }
            processedToolCallIds.add(tc.id);
            if (!isGenuineWriteSuccess(result)) continue;
            const normalizedName = normalizeLimenToolName(tc.name);
            for (const target of NORMALIZED_WRITE_TOOL_TARGETS[normalizedName] ?? []) {
                targets.add(target);
            }
            // 动态区写成功就先发整组刷新兜底，再尽量给出精确键（见 ACTIVITY_REFRESH_ALL_KEY）。
            if (ACTIVITY_WRITE_TOOLS.has(normalizedName)) {
                activityRefreshKeys?.add(ACTIVITY_REFRESH_ALL_KEY);
            }
            const activityRefreshKey = extractActivityRefreshKey(tc.name, tc.args);
            if (activityRefreshKey) activityRefreshKeys?.add(activityRefreshKey);
        }
    }

    return targets;
}

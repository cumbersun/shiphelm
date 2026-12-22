const originalMetrics = {
    progress: {
        title: '需求进展',
        description: '盘点当前生命周期状态，查看需求正在推进的阶段。',
        rule: '每条可见需求按当前状态计一次。明细同时展示当前节点或阶段。',
    },
    releasePlan: {
        title: '项目内需求计划上线全景',
        description: '查看计划上线分布、待排期及过期未登记的需求。',
        rule: '按发布任务的最晚计划结束日分组。发布登记可补录。跟进清单独立于时间窗口，排除已登记、已完成和已终止需求。',
    },
    assignment: {
        title: '任务分配与排期',
        description: '交叉查看经办人和截止日是否齐全。',
        rule: '仅计待处理和进行中的需求阶段任务。每项任务一位当前经办人，有截止日即有排期，只有开始日归入未排期。',
    },
    backlog: {
        title: '每人待办与逾期',
        description: '对比每位经办人的逾期、待到期及缺截止日任务。',
        rule: '与任务分配图使用同一批待办。按 UTC+8 自然日判断，今天到期仍属未逾期；无截止日单列。',
    },
    bugOwners: {
        title: '每人经办的未关闭 Bug 数',
        description: '按经办人查看缺陷积压，突出 P0 和 P1。',
        rule: '包含已解决待关闭、挂起和重开的 Bug。经办人取关联工作项，同人同 Bug 去重；多人经办会分别计入，项目总数按 Bug 去重。',
    },
    bugRequirements: {
        title: '各需求关联的未关闭 Bug 数',
        description: '按缺陷积压量排列需求，查看对应 Bug。',
        rule: '统计本项目可见的未关闭 Bug。未关联、关联需求不在可见项目清单的 Bug 分列。',
    },
    cycle: {
        title: '需求创建至完成历时',
        description: '按完成日观察交付历时分布和中位数。',
        rule: '仅计已完成需求，按完成日入窗。以完成时间减创建时间计算自然历时，包含等待。缺少时间或倒序记录单列。',
    },
    discovery: {
        title: 'Bug 发现阶段 × 严重度',
        description: '交叉查看各发现阶段登记的缺陷数量和严重度。',
        rule: '按创建日入窗。每个 Bug 只落一格，缺值单列。阶段取登记值，普通创建入口默认测试。',
    },
};
export const overviewKinds = Object.keys(originalMetrics) as (keyof typeof originalMetrics)[];
export const metrics = {
    ...originalMetrics,
    weeklyFlow: {
        title: '每周交付趋势',
        description: '每周接进多少需求，完成了多少需求或阶段任务？',
        rule: '需求按创建日、完成日分别归周。任务按完成日归周。末周截至观察日。',
    },
    composition: {
        title: '需求构成',
        description: '项目里哪些优先级、哪些需求类型占得多？',
        rule: '两个维度都是单值。需求类型沿用创建时的流程模板，同一模板下的需求合并计数。',
    },
    participation: {
        title: '需求参与覆盖',
        description: '哪些角色、哪些产品端参与面最广？',
        rule: '按有效参与关系或信息审查所属端统计。组内按需求去重，同一需求可跨组。',
    },
    taskVolume: {
        title: '任务量与状态',
        description: '谁承担了多少任务，任务集中在哪个阶段？',
        rule: '三种视图共用全部有效阶段任务。每项任务只归一位当前经办人，完成、跳过、未分配分别保留。阶段按任务所属节点归集。',
    },
    schedule: {
        title: '成员排期日历',
        description: '谁在哪一天交付扎堆，谁有多项工作同时排期？',
        rule: '同一项周一到周五的任务，在并行视图占五天，在到期视图只占周五。并行按计划起止日展开，仅有截止日按单日展示。',
    },
    punctuality: {
        title: '到期任务按时率与逾期积压',
        description: '到期承诺兑现了多少，剩下的任务拖了多久？',
        rule: '截止日在窗口内且早于今天的有效任务作分母，跳过项排除，缺完成时间单列。全部逾期清单跨窗口，按逾期天数排序。',
    },
    estimate: {
        title: '待办任务估时分布',
        description: '哪些待办过大，需要拆分？还有多少没有估时？',
        rule: '按预计人天分桶，柱高表示任务数。缺估时单列，不算零天。',
    },
    bugStatus: {
        title: '未关闭 Bug 与处理状态',
        description: '现在积压多少缺陷，高严重度缺陷卡在哪个环节？',
        rule: '饼图固定取未关闭 Bug，含已解决待关闭；矩阵按当前状态和严重度分组，可切换是否纳入已关闭。',
    },
    bugFinders: {
        title: '各成员发现的 Bug',
        description: '所选期间，每位成员登记发现了哪些缺陷？',
        rule: '按登记日入窗，按登记发现人分组。发现人可能与创建人、经办人不同，未填写单列。',
    },
    bugTypes: {
        title: 'Bug 类型与业务线分布',
        description: '主要是哪类缺陷，又集中在哪条业务线？',
        rule: '范围在切换视图时保留。每个 Bug 只归入一条主导业务线，点业务线可继续查看该线的类型及明细。',
    },
    bugCycle: {
        title: 'Bug 登记至解决历时',
        description: '解决一个 Bug 通常需要多久，哪些 Bug 用时较长？',
        rule: '按最近一次解决日期入窗。当前已解决或已关闭且时间有效的 Bug 各计一次。历时包含等待时间。缺解决时间的记录跨窗口单列。',
    },
    bugDaily: {
        title: '每日新增与解决的 Bug 数',
        description: '对照每日新增缺陷和解决记录，查看当天处理明细。',
        rule: '按 UTC+8 自然日统计。新增按 Bug 登记日计数。解决事件按每次进入已解决计数，重开后再解决会再次计入。历史覆盖取决于动态记录。最近登记视图按每个 Bug 的最近解决时间计一次。',
    },
    taskEffort: {
        title: '任务量与预估工作量',
        description: '按需求主导业务线或涉及端比较任务数、预估人天与估时覆盖。',
        rule: '统计可见需求的阶段任务，排除已跳过。涉及端来自所属需求，各端可重复展示，项目合计按任务去重。缺估时且实际起止时间有效时，可单独查看经过的自然天数，其中包含等待。',
    },
};
export const views: Partial<Record<MetricKind, { label: string; alias: string }[]>> = {
    bugDaily: [
        { label: '解决事件', alias: '每日新增与解决次数' },
        { label: '最近登记', alias: '最近一次解决登记' },
    ],
    taskEffort: [
        { label: '主导业务线', alias: '各业务线任务量与预估工作量' },
        { label: '涉及端', alias: '各端人力投入与预估工作量' },
    ],
    weeklyFlow: [
        { label: '需求新增与完成', alias: '每周新增与完成' },
        { label: '任务完成', alias: '每周完成任务数' },
    ],
    composition: [
        { label: '优先级', alias: '需求优先级占比' },
        { label: '需求类型', alias: '需求类型占比（原需求模板占比）' },
    ],
    participation: [
        { label: '按角色', alias: '各角色参与需求数' },
        { label: '按产品端', alias: '各产品端涉及需求数' },
    ],
    progress: [
        { label: '当前状态', alias: '需求进展' },
        { label: '进行中积压', alias: '未完成需求积压天数' },
        { label: '暂停积压', alias: '暂停需求积压天数' },
    ],
    releasePlan: [
        { label: '近期计划', alias: '需求计划上线' },
        { label: '发布日历', alias: '需求发布节奏日历' },
    ],
    taskVolume: [
        { label: '按经办人', alias: '每人经办任务总数' },
        { label: '按阶段', alias: '各阶段的任务量' },
        { label: '整体状态', alias: '任务状态占比' },
    ],
    schedule: [
        { label: '当天到期', alias: '每人每天到期的任务数' },
        { label: '当天并行', alias: '每人每天并行排期任务数' },
    ],
    punctuality: [
        { label: '到期兑现', alias: '到期任务按时完成情况' },
        { label: '全部逾期', alias: '未完成任务逾期天数' },
    ],
    estimate: [{ label: '估时区间', alias: '待办任务估时分布' }],
    bugStatus: [
        { label: '未关闭饼图', alias: '未关闭 Bug' },
        { label: '处理状态矩阵', alias: 'Bug 严重度与处理状态' },
    ],
    bugFinders: [{ label: '按发现人', alias: '每人发现的 Bug 数' }],
    bugTypes: [
        { label: '类型分布', alias: 'Bug 类型分布' },
        { label: '按业务线展开', alias: '业务线内的缺陷集中在哪些类型' },
    ],
    discovery: [
        { label: '发现阶段矩阵', alias: 'Bug 发现阶段与严重度' },
        { label: '生产登记日历', alias: '生产阶段缺陷登记日历' },
    ],
};
export type MetricKind = keyof typeof metrics;
export function defaultMetricView(kind: MetricKind) {
    return kind === 'releasePlan' ? 1 : 0;
}
export const metricKinds = Object.keys(metrics) as MetricKind[];
export function isMetric(kind: string): kind is MetricKind {
    return Object.prototype.hasOwnProperty.call(metrics, kind);
}

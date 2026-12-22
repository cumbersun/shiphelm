import type { CaseGraphCase, CaseGraphGroup } from '@/api/testCase';
import { caseStatusDef, caseStatusName, CASE_STATUS_FIELD, normalizePriority, parseSteps, PRIO_COLORS, stripMarks, type FieldMark } from './markdownFields';

/**
 * 数据契约隔离层：graph 响应 → mind-elixir 节点树（纯函数，不依赖 DOM / mind-elixir 运行时）。
 * root=集合名，一级=分组树，叶=用例标题（带 display_no 前缀）；
 * DRAFT 用例灰显，DEPRECATED 删除线；默认折叠到分组级。
 * 节点结构与 mind-elixir 的 NodeObj 结构兼容（在页面侧直接交给 instance.init）。
 */

export interface CaseMindNodeStyle {
    fontSize?: string;
    color?: string;
    background?: string;
    fontWeight?: string;
}

export interface CaseMindNode {
    id: string;
    topic: string;
    children?: CaseMindNode[];
    expanded?: boolean;
    style?: CaseMindNodeStyle;
    /** mind-elixir 原生支持：转义后包一层删除线，避免注入 */
    dangerouslySetInnerHTML?: string;
    /** mind-elixir 原生标签徽标：等级 / 测试类型（不影响 topic 文本与行内编辑） */
    tags?: string[];
}

export type CaseMindNodeMeta =
    | { kind: 'root' }
    | { kind: 'group'; group: CaseGraphGroup }
    | { kind: 'case'; caseItem: CaseGraphCase }
    /** 分组说明（aacw「接口前提」等）：只读节点，随 md 原文编辑 */
    | { kind: 'note'; groupId: string }
    /** md 用例的字段子节点（前置条件 / 步骤 / 预期）：mark 是回写正文的坐标（照 qc-infra 的 gateaiAacw） */
    | { kind: 'field'; caseId: string; mark: FieldMark; label: string };

export interface CaseMindmapModel {
    nodeData: CaseMindNode;
    metaById: Map<string, CaseMindNodeMeta>;
    groupCount: number;
    caseCount: number;
}

export const CASE_MIND_ROOT_ID = 'case-mind-root';

/** buildCaseMindmap 的最小输入：集合图谱响应与用例文档图谱（root 名=文档名）都满足。 */
export interface CaseMindmapSource {
    set?: { name?: string; doc_key?: string } | null;
    groups?: CaseGraphGroup[];
    cases?: CaseGraphCase[];
}

const MUTED_TEXT_COLOR = 'var(--color-text-text-tertiary, #9aa0a6)';

/** 节点评审态角标颜色：评审中蓝 / 待修复橙 / 已通过绿。 */
const REVIEW_DOT_COLORS: Record<string, string> = {
    IN_REVIEW: 'var(--color-function-info, #2e90fa)',
    NEED_FIX: 'var(--color-function-warning, #f79009)',
    APPROVED: 'var(--color-function-success, #12b76a)',
};

/** 进行中评审里本轮标记的角标颜色：通过绿 / 待修复橙 / 疑问黄；未标记沿用 effective 状态色（评审中蓝）。 */
const REVIEW_MARK_DOT_COLORS: Record<string, string> = {
    PASS: 'var(--color-function-success, #12b76a)',
    NEED_FIX: 'var(--color-function-warning, #f79009)',
    QUESTION: 'var(--color-function-caution, #ca8a04)',
};

export function groupNodeId(groupId: string): string {
    return `g__${groupId}`;
}

export function caseNodeId(caseId: string): string {
    return `c__${caseId}`;
}

/**
 * 节点 id 只用 `__` 作分隔、不用冒号：mind-elixir 内部按 `[data-nodeid=me<id>]`（属性值不加引号）查节点，
 * 冒号会让选择器失效（删节点后选相邻节点时抛错、operation 事件发不出来）。
 * 分组说明节点 id（d__分组 id）；说明的每一行是它的子节点（d__分组 id__行号）。
 */
export function noteNodeId(groupId: string): string {
    return `d__${groupId}`;
}

export function isNoteNodeId(nodeId: string): boolean {
    return nodeId.startsWith('d__');
}

/** 用例字段子节点 id（f__用例 id__后缀），后缀 pre / s0 / x0 / overall。 */
export function fieldNodeId(caseId: string, suffix: string): string {
    return `f__${caseId}__${suffix}`;
}

export function isFieldNodeId(nodeId: string): boolean {
    return nodeId.startsWith('f__');
}

export const EMPTY_FIELD_TEXT = '（无）';

const NOTE_LINE_LIMIT = 50;
const NOTE_LIST_MARKER_RE = /^(?:[-*+]|\d+[.、)）])\s+/;

/** 分组说明 → 行节点：去空行、剥列表标记、最多 50 行（超出并成一行省略号）。 */
export function splitNoteLines(description: string): string[] {
    const lines = description
        .split('\n')
        .map((line) => line.trim().replace(NOTE_LIST_MARKER_RE, ''))
        .filter(Boolean);
    if (lines.length <= NOTE_LINE_LIMIT) return lines;
    return [...lines.slice(0, NOTE_LINE_LIMIT), '…'];
}

export function escapeHtml(text: string): string {
    return text
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
}

function bySortKey<T extends { sort_key: string }>(a: T, b: T): number {
    if (a.sort_key === b.sort_key) return 0;
    return a.sort_key < b.sort_key ? -1 : 1;
}

/** display_no<=0（草稿新建的临时用例）不带编号前缀；withNo=false（md 真源集合，用例自带文档编号）同样只显示标题。 */
export function buildCaseTopic(caseItem: CaseGraphCase, withNo = true): string {
    if (!withNo || caseItem.display_no <= 0) return caseItem.data.title;
    return `#${caseItem.display_no} ${caseItem.data.title}`;
}

/** 等级/测试类型徽标（TC_M05_002）：空值过滤后的短标签列表；优先级能归一到 P0~P3 的只显示档位（原值进 title）。 */
export function buildCaseBadges(caseItem: CaseGraphCase): string[] {
    const level = (caseItem.data.level ?? '').trim();
    return [normalizePriority(level) || level, caseItem.data.test_type]
        .map((value) => (value ?? '').trim())
        .filter(Boolean);
}

/** 用例状态（正文「用例状态」字段，qc-infra 同表）：[状态名, 颜色]；未标返回 undefined。 */
export function caseStatusOf(caseItem: CaseGraphCase): { name: string; icon: string; color: string } | undefined {
    const name = caseStatusName(caseItem.data.custom_fields?.[CASE_STATUS_FIELD]);
    return name ? caseStatusDef(name) : undefined;
}

const BADGE_CHIP_STYLE = 'display:inline-block;margin-right:4px;padding:0 4px;border-radius:3px;font-size:10px;line-height:1.5;'
    + 'background:var(--color-bg-tertiary, rgba(0,0,0,0.08));color:var(--color-text-text-secondary, #666);vertical-align:middle';

/**
 * 单个用例 → 脑图节点视图（等级/类型徽标 + 样式/评审角标/废弃删除线），编辑态同步节点视图时亦复用。
 * draftLabel：普通集合传「草稿」文案，DRAFT 用例在标题上方加一颗灰徽标（解释灰显、不计入用例数）；md 集合不传。
 * reviewMark：进行中评审里该用例的本轮标记（PASS / NEED_FIX / QUESTION），有就按标记着角标色，没有按 effective 状态。
 */
export function buildCaseMindNode(caseItem: CaseGraphCase, withNo = true, draftLabel?: string, reviewMark?: string): CaseMindNode {
    const topic = buildCaseTopic(caseItem, withNo);
    const node: CaseMindNode = { id: caseNodeId(caseItem.id), topic };
    const struck = caseItem.lifecycle === 'DEPRECATED';
    if (caseItem.lifecycle === 'DRAFT' || struck) {
        node.style = { color: MUTED_TEXT_COLOR };
    }
    const badges = buildCaseBadges(caseItem);
    const dotColor = (reviewMark && REVIEW_MARK_DOT_COLORS[reviewMark]) || REVIEW_DOT_COLORS[caseItem.effective_review_state];
    const status = caseStatusOf(caseItem);
    const prioColor = PRIO_COLORS[normalizePriority(caseItem.data.level)];
    // 草稿用例（服务端 lifecycleFor：标题 / 步骤 / 预期 / 必填字段不全判 DRAFT）：普通集合给「草稿」徽标
    const draftHtml = draftLabel && caseItem.lifecycle === 'DRAFT'
        ? `<span style="${BADGE_CHIP_STYLE}">${escapeHtml(draftLabel)}</span>`
        : '';
    // 徽标/状态/角标/删除线任一存在就走 HTML（原生 tags 画在标题下方，和状态行混用时两种样式不统一）
    if (struck || dotColor || status || badges.length > 0 || draftHtml) {
        const text = struck
            ? `<span style="text-decoration:line-through">${escapeHtml(topic)}</span>`
            : escapeHtml(topic);
        const dot = dotColor
            ? `<span style="display:inline-block;width:6px;height:6px;border-radius:50%;background:${dotColor};margin-right:4px;vertical-align:middle"></span>`
            : '';
        // HTML 节点 mind-elixir 不再渲染原生 tags，徽标并入 HTML；状态 pill 按状态色描边（qc-infra 同款）
        const badgeHtml = badges.map((badge, index) => {
            const color = index === 0 && prioColor ? `color:${prioColor};` : '';
            return `<span style="${BADGE_CHIP_STYLE}${color}">${escapeHtml(badge)}</span>`;
        }).join('');
        const statusHtml = status
            ? `<span style="${BADGE_CHIP_STYLE}color:${status.color};border:1px solid ${status.color};background:transparent">${status.icon} ${escapeHtml(status.name)}</span>`
            : '';
        // 徽标/状态单独一行放在标题上方（qc-infra 同款分行结构），不挤在标题前面
        const head = draftHtml + badgeHtml + statusHtml;
        node.dangerouslySetInnerHTML = head
            ? `<div style="display:flex;flex-wrap:wrap;align-items:center;gap:2px;margin-bottom:2px;line-height:1.3">${dot}${head}</div><div>${text}</div>`
            : dot + text;
    }
    return node;
}

export type CaseDetailDialect = 'case_design' | 'aacw' | string | undefined;

/**
 * md 用例的字段子节点（移植 qc-infra buildAacwFieldChildren / buildCaseMindChildren 的结构）：
 * 前置条件 → 各步骤（预期挂为步骤子节点）→ 场景级总预期。topic 是可就地编辑的值（锚点已剥），
 * 标签走 tags；meta.mark 给回写定位。分列模板的预期节点即便为空也给出，好直接填。
 */
export function buildCaseDetailNodes(caseItem: CaseGraphCase, dialect: CaseDetailDialect): Array<{ node: CaseMindNode; meta: CaseMindNodeMeta }> {
    const det = parseSteps(caseItem.raw ?? '');
    const ui = dialect === 'case_design';
    const out: Array<{ node: CaseMindNode; meta: CaseMindNodeMeta }> = [];
    const make = (suffix: string, label: string, value: string, mark: FieldMark): { node: CaseMindNode; meta: CaseMindNodeMeta } => {
        const text = stripMarks(value).trim();
        const node: CaseMindNode = { id: fieldNodeId(caseItem.id, suffix), topic: text || EMPTY_FIELD_TEXT, tags: [label], expanded: true };
        if (!text) node.style = { color: MUTED_TEXT_COLOR };
        return { node, meta: { kind: 'field', caseId: caseItem.id, mark, label } };
    };
    out.push(make('pre', ui ? '前置条件' : det.preKey, det.pre, { field: det.preKey }));
    det.rows.forEach((row, index) => {
        const stepMark: FieldMark = det.split
            ? { field: det.stepKey, stepIndex: index, part: 'row' }
            : det.multi ? { field: det.stepKey, stepIndex: index, part: 'action' } : { field: det.inputKey };
        const expectMark: FieldMark = det.split
            ? { field: det.expectKey, stepIndex: index, part: 'row' }
            : det.multi ? { field: det.stepKey, stepIndex: index, part: 'expect' } : { field: det.expectKey };
        const stepLabel = det.multi ? `${ui ? '操作' : '步骤'} #${row.n}` : det.inputKey;
        const step = make(`s${index}`, stepLabel, row.action, stepMark);
        if (det.split || String(row.expect ?? '').trim()) {
            const expect = make(`x${index}`, ui ? '期望结果' : '预期', row.expect, expectMark);
            step.node.children = [expect.node];
            out.push(step, expect);
        } else {
            out.push(step);
        }
    });
    if (det.multi && String(det.overallExpect ?? '').trim()) {
        out.push(make('overall', ui ? '期望结果' : '预期', det.overallExpect, { field: det.expectKey, part: 'overall' }));
    }
    return out;
}

export interface BuildCaseMindmapOptions {
    /** 分组说明节点的标题（i18n 文案），缺省「说明」。 */
    descriptionLabel?: string;
    /** md 用例挂字段子节点（前置条件 / 步骤 / 预期），用例节点默认折叠。 */
    detailNodes?: boolean;
    /** md 方言：决定字段子节点的标签文案。 */
    dialect?: CaseDetailDialect;
    /** 筛选放行的用例 id 集合；给了就只画这些用例，子树里没有可见用例的分组整枝不画。 */
    visibleCaseIds?: ReadonlySet<string> | null;
    /** 跨重建的展开记忆（节点 id → 展开与否），优先于默认折叠规则。 */
    expandedById?: ReadonlyMap<string, boolean>;
    /** 搜索/筛选生效时强制展开全部分组（用例内部仍按记忆/默认），让命中用例直接可见。 */
    forceExpandGroups?: boolean;
    /** 普通集合：DRAFT 用例节点的「草稿」徽标文案；md 集合不传（用例数按解析条数算，不标草稿）。 */
    draftLabel?: string;
    /** 进行中评审的本轮标记（case id → PASS / NEED_FIX / QUESTION），画成节点角标色。 */
    reviewMarks?: ReadonlyMap<string, string>;
}

/**
 * graph 响应 → 脑图模型。
 * @param collapseToGroups 默认 true：含用例子节点的分组默认折叠（性能：默认折叠到分组级）。
 */
export function buildCaseMindmap(graph: CaseMindmapSource, collapseToGroups = true, options: BuildCaseMindmapOptions = {}): CaseMindmapModel {
    const metaById = new Map<string, CaseMindNodeMeta>();
    const root: CaseMindNode = {
        id: CASE_MIND_ROOT_ID,
        topic: graph.set?.name ?? '',
        children: [],
        expanded: true,
    };
    metaById.set(root.id, { kind: 'root' });

    const groups = [...(graph.groups ?? [])].sort(bySortKey);
    const nodeByGroupId = new Map<string, CaseMindNode>();
    const descriptionLabel = options.descriptionLabel ?? '说明';
    for (const group of groups) {
        const node: CaseMindNode = { id: groupNodeId(group.id), topic: group.name, children: [], expanded: true };
        nodeByGroupId.set(group.id, node);
        metaById.set(node.id, { kind: 'group', group });
        // 分组说明（aacw「接口前提」）：挂在分组下的第一个子节点，逐行成子节点，灰显只读
        const noteLines = group.description ? splitNoteLines(group.description) : [];
        if (noteLines.length > 0) {
            const note: CaseMindNode = {
                id: noteNodeId(group.id),
                topic: descriptionLabel,
                expanded: false,
                style: { color: MUTED_TEXT_COLOR },
                children: noteLines.map((line, index) => ({ id: `${noteNodeId(group.id)}__${index}`, topic: line, style: { color: MUTED_TEXT_COLOR } })),
            };
            node.children!.push(note);
            metaById.set(note.id, { kind: 'note', groupId: group.id });
            for (const child of note.children ?? []) metaById.set(child.id, { kind: 'note', groupId: group.id });
        }
    }
    // 两遍：先建节点再挂树，分组顺序与父子声明顺序无关
    for (const group of groups) {
        const node = nodeByGroupId.get(group.id)!;
        const parent = group.parent_id ? nodeByGroupId.get(group.parent_id) : undefined;
        (parent ?? root).children!.push(node);
    }

    const visible = options.visibleCaseIds;
    const cases = [...(graph.cases ?? [])].sort(bySortKey).filter((caseItem) => !visible || visible.has(caseItem.id));
    const groupsWithCases = new Set<string>();
    // md 真源集合（doc_key 非空）：用例节点只显示标题，不加「#序号」前缀（编号在文档正文里）
    const withNo = !graph.set?.doc_key;
    for (const caseItem of cases) {
        const node = buildCaseMindNode(caseItem, withNo, options.draftLabel, options.reviewMarks?.get(caseItem.id));
        metaById.set(node.id, { kind: 'case', caseItem });
        if (options.detailNodes) {
            const details = buildCaseDetailNodes(caseItem, options.dialect);
            for (const detail of details) metaById.set(detail.node.id, detail.meta);
            // 只挂顶层字段节点（预期已是步骤的子节点）
            const nested = new Set(details.flatMap((detail) => (detail.node.children ?? []).map((child) => child.id)));
            node.children = details.map((detail) => detail.node).filter((child) => !nested.has(child.id));
            node.expanded = false; // 用例节点默认折叠步骤子层，减少初始节点量
        }
        const parent = caseItem.group_id ? nodeByGroupId.get(caseItem.group_id) : undefined;
        (parent ?? root).children!.push(node);
        if (parent) groupsWithCases.add(caseItem.group_id!);
    }

    if (visible) {
        // 筛选态：子树里没有可见用例的分组整枝剪掉（qc-infra subtreeHasVisibleInList）
        const childGroups = new Map<string, CaseGraphGroup[]>();
        for (const group of groups) {
            const key = group.parent_id ?? '';
            childGroups.set(key, [...(childGroups.get(key) ?? []), group]);
        }
        const hasVisible = (group: CaseGraphGroup): boolean => groupsWithCases.has(group.id) || (childGroups.get(group.id) ?? []).some(hasVisible);
        const prune = (node: CaseMindNode) => {
            node.children = (node.children ?? []).filter((child) => {
                const meta = metaById.get(child.id);
                if (meta?.kind !== 'group') return true;
                if (hasVisible(meta.group)) {
                    prune(child);
                    return true;
                }
                metaById.delete(child.id);
                return false;
            });
        };
        prune(root);
    }

    if (collapseToGroups) {
        for (const groupId of groupsWithCases) {
            const node = nodeByGroupId.get(groupId);
            if (node) node.expanded = false;
        }
    }
    if (options.forceExpandGroups) {
        for (const node of nodeByGroupId.values()) node.expanded = true;
    }
    if (options.expandedById) {
        const memory = options.expandedById;
        const apply = (node: CaseMindNode) => {
            const remembered = memory.get(node.id);
            const kind = metaById.get(node.id)?.kind;
            if (remembered !== undefined && !(options.forceExpandGroups && kind === 'group')) node.expanded = remembered;
            for (const child of node.children ?? []) apply(child);
        };
        apply(root);
    }

    return {
        nodeData: root,
        metaById,
        groupCount: groups.length,
        caseCount: cases.length,
    };
}

/** 脑图节点 id → 用例（分组/根节点返回 undefined），供点击节点打开详情抽屉。 */
export function findCaseByNodeId(model: CaseMindmapModel, nodeId: string): CaseGraphCase | undefined {
    const meta = model.metaById.get(nodeId);
    return meta?.kind === 'case' ? meta.caseItem : undefined;
}

/**
 * 节点 id → 其祖先链节点 id（根→…→父，不含根与自身）。
 * 供「定位节点」先逐级展开折叠的分组；节点不存在时返回空数组。
 */
export function findNodeAncestorIds(model: CaseMindmapModel, nodeId: string): string[] {
    const walk = (node: CaseMindNode, trail: string[]): string[] | undefined => {
        if (node.id === nodeId) return trail;
        for (const child of node.children ?? []) {
            const found = walk(child, [...trail, node.id]);
            if (found) return found;
        }
        return undefined;
    };
    const trail = walk(model.nodeData, []);
    if (!trail) return [];
    return trail.filter((id) => id !== CASE_MIND_ROOT_ID);
}

export interface CaseMindSearchHit {
    nodeId: string;
    topic: string;
}

/** 关键字搜索脑图节点（分组名 / 用例标题含 #编号前缀），大小写不敏感，按树序返回。 */
export function searchCaseMindNodes(model: CaseMindmapModel, keyword: string): CaseMindSearchHit[] {
    const normalized = keyword.trim().toLowerCase();
    if (!normalized) return [];
    const hits: CaseMindSearchHit[] = [];
    const walk = (node: CaseMindNode) => {
        if (node.id !== CASE_MIND_ROOT_ID && node.topic.toLowerCase().includes(normalized)) {
            hits.push({ nodeId: node.id, topic: node.topic });
        }
        for (const child of node.children ?? []) walk(child);
    };
    walk(model.nodeData);
    return hits;
}

import type { CaseData } from '@/api/testCase';

/**
 * md 用例正文（标题行之下的原文块）的字段 / 步骤级读写。
 * 移植自 qc-infra 脑图页 app/static/case-mindmap/shell.html 的 AACW 正文函数
 * （parseAacwFields / aacw取字段 / parseAacwSteps / aacwFieldRange / aacw写字段块 / aacwFieldBlock /
 * aacwJoinStep / aacw切编号段 / aacw单列步骤操作 / aacwApplyStepOp / aacwApplyFieldEdit /
 * 正文写状态 / stripAacwMarks / reattachAacwMarks / aacwNewCaseBody），规则逐条对齐、只改函数名。
 * 两种方言的 md 正文都是「字段行 + 编号列表」形态，这套逐字回写对 case_design / aacw 通用：
 * 只重写目标字段（或目标步骤）所在行，其余字节原样保留。
 */

export type FieldForm = 'bold' | 'dash';

/** `**键**: 值` 粗体字段行 */
const BOLD_FIELD_RE = /^\*\*.+?\*\*\s*[:：]/;
/** 字段头：`- 键：值` 或 `**键**: 值`（键允许含 * 与括注，再由 normKey 归一） */
const FIELD_HEAD_RE = /^(?:-\s+|(?=\*\*))(.+?)\s*[:：]\s*(.*)$/;
/** 仅无缩进的 `- ` / `**` 行视作字段头；缩进行归上一字段子项 */
const FIELD_HEAD_START_RE = /^(?:-\s|\*\*)/;
const STATUS_LINE_RE = /^[ \t]*(?:-[ \t]*|\*\*)用例状态\*{0,2}[ \t]*[：:]/;
const TYPE_LINE_RE = /^[ \t]*(?:-[ \t]*|\*\*)类型\*{0,2}[ \t]*[：:]/;
/** 行尾断言映射锚点 `<!-- ASxx -->`：机读契约，展示/编辑时剥掉，写盘时按行序补回 */
const MARK_RE = /\s*<!--[^>]*-->\s*$/;
const NUM_LINE_RE = /^\s*(\d+)[.、]\s*(.*)$/;

function toLines(body: string | undefined | null): string[] {
    return String(body ?? '').replace(/\r\n/g, '\n').split('\n');
}

/** 字段头 key 归一：剥 ** 粗体与首个「（(【[」起的注释尾 */
export function normKey(key: string): string {
    return String(key ?? '').replace(/\*\*/g, '').replace(/[（(【[].*$/, '').trim();
}

/** 正文的字段形态：看第一条字段头是粗体还是短横（都没有按粗体） */
export function bodyFieldForm(body: string): FieldForm {
    for (const line of toLines(body)) {
        if (BOLD_FIELD_RE.test(line)) return 'bold';
        if (/^-\s/.test(line)) return 'dash';
    }
    return 'bold';
}

export interface NumberedItem {
    n: string;
    text: string;
}

/** 编号列表文本 → [{n, text}]（顶层 `N.` 起段，续行并入该段、去首缩进） */
export function splitNumbered(text: string): NumberedItem[] {
    const rows: NumberedItem[] = [];
    let cur: NumberedItem | null = null;
    for (const line of String(text ?? '').split('\n')) {
        const m = NUM_LINE_RE.exec(line);
        if (m) {
            cur = { n: m[1], text: m[2] };
            rows.push(cur);
        } else if (cur && line.trim()) {
            cur.text += `\n${line.replace(/^\s+/, '')}`;
        }
    }
    return rows;
}

/** 四要素角色 → 本文档实际用的字段名（规范形态在前、历史形态在后；与 qc-infra `_常量_场景.用例角色别名` 同表） */
export const ROLE_ALIASES = {
    pre: ['前置条件'],
    input: ['测试数据', '入参'],
    step: ['步骤', '测试步骤'],
    expect: ['预期', '预期结果', '跨步校验'],
} as const;

export type FieldRole = keyof typeof ROLE_ALIASES;

export function roleField(fields: BodyField[], role: FieldRole): string {
    const aliases = ROLE_ALIASES[role];
    for (const key of aliases) {
        if (fields.some((field) => field.key === key)) return key;
    }
    return aliases[0];
}

/** 逐行剥掉行尾锚点（仅用于展示与编辑输入，绝不用于写盘） */
export function stripMarks(text: string | undefined | null): string {
    return String(text ?? '').split('\n').map((line) => line.replace(MARK_RE, '')).join('\n');
}

/** 按行序把原文的锚点补回编辑后的文本：行还在→锚点跟着在；行被删→锚点随之消失；新增行没有锚点 */
export function reattachMarks(newText: string | undefined | null, origText: string | undefined | null): string {
    const marks = String(origText ?? '').split('\n').map((line) => {
        const m = MARK_RE.exec(line);
        return m ? m[0].trim() : '';
    });
    return String(newText ?? '').split('\n').map((line, i) => {
        if (MARK_RE.test(line)) return line;
        return marks[i] ? `${line.replace(/\s+$/, '')} ${marks[i]}` : line;
    }).join('\n');
}

export interface BodyField {
    key: string;
    value: string;
}

/** 正文 → 字段列表：顶层 `- 字段：值` / `**字段**: 值` 为字段，缩进子项 / 续行并入其值 */
export function parseFields(content: string | undefined | null): BodyField[] {
    const fields: BodyField[] = [];
    let cur: BodyField | null = null;
    for (const raw of toLines(content)) {
        const line = raw.replace(/\s+$/, '');
        const m = FIELD_HEAD_START_RE.test(line) ? FIELD_HEAD_RE.exec(line) : null;
        if (m) {
            cur = { key: normKey(m[1]), value: (m[2] ?? '').trim() };
            fields.push(cur);
        } else if (cur && line.trim()) {
            cur.value += (cur.value ? '\n' : '') + line.replace(/^\s+/, '');
        }
    }
    return fields;
}

/** 字段名 → 值；同名字段按出现序换行拼接、不丢后来的那几份 */
export function fieldValue(fields: BodyField[], key: string): string {
    return fields.filter((field) => field.key === key).map((field) => field.value).join('\n').replace(/^\n+|\n+$/g, '');
}

export interface StepRow {
    n: string;
    action: string;
    expect: string;
}

export interface ParsedSteps {
    pre: string;
    rows: StepRow[];
    /** 正文有「步骤」字段（分步用例）；否则单接口用例按 入参/预期 组织 */
    multi: boolean;
    /** 分列形态：步骤与预期各是一列编号项，按位配对 */
    split: boolean;
    preKey: string;
    inputKey: string;
    stepKey: string;
    expectKey: string;
    /** 未并入某一步的场景级总预期 */
    overallExpect: string;
}

/**
 * 正文 → {pre, rows}：分列形态按位配对；带箭头的历史正文按「→ 预期」(或首个全角冒号)拆 操作/预期；
 * 单接口用例（无步骤字段）一步：action=入参、expect=预期。
 */
export function parseSteps(content: string | undefined | null): ParsedSteps {
    const fields = parseFields(content);
    const get = (key: string) => fieldValue(fields, key);
    const preKey = roleField(fields, 'pre');
    const inputKey = roleField(fields, 'input');
    const stepKey = roleField(fields, 'step');
    const expectKey = roleField(fields, 'expect');
    const expectTop = get(expectKey);
    const stepText = get(stepKey);
    const stepItems = splitNumbered(stepText);
    const expectItems = splitNumbered(expectTop);
    const hasArrow = stepItems.some((item) => /→/.test(item.text));
    const base = { preKey, inputKey, stepKey, expectKey };
    // 与 qc-infra 的差异：它要求两列都已有条目才算分列；本侧两种方言的正文都是分列模板，
    // 只要步骤与预期两个字段都在（哪怕还是空骨架）就按分列处理，新建用例的第一步才不会写成箭头形态。
    const hasBoth = fields.some((f) => f.key === stepKey) && fields.some((f) => f.key === expectKey);
    if ((hasBoth || (stepItems.length && expectItems.length)) && !hasArrow) {
        const rows = stepItems.map((item, i) => ({ n: item.n, action: item.text, expect: expectItems[i]?.text ?? '' }));
        const rest = expectItems.slice(stepItems.length).map((item) => `${item.n}. ${item.text}`).join('\n');
        return { pre: get(preKey), rows, multi: true, split: true, ...base, overallExpect: rest };
    }
    let rows: StepRow[] = [];
    let expectMerged = false;
    if (stepText) {
        const raw: NumberedItem[] = [];
        let cur: NumberedItem | null = null;
        for (const line of stepText.split('\n')) {
            const m = NUM_LINE_RE.exec(line);
            if (m) {
                cur = { n: m[1], text: m[2] };
                raw.push(cur);
            } else if (cur) {
                cur.text += `\n${line}`;
            }
        }
        rows = raw.map((item) => {
            const arrow = item.text.split(/→\s*预期[:：]?\s*|→\s*/);
            if (arrow.length >= 2) return { n: item.n, action: arrow[0].trim(), expect: arrow.slice(1).join(' → ').trim() };
            const ci = item.text.indexOf('：');
            if (ci > 0 && ci < item.text.length - 1) return { n: item.n, action: item.text.slice(0, ci).trim(), expect: item.text.slice(ci + 1).trim() };
            return { n: item.n, action: item.text.trim(), expect: '' };
        });
        if (!rows.length) {
            rows = [{ n: '1', action: stepText, expect: expectTop }];
            expectMerged = true;
        }
    } else {
        rows = [{ n: '1', action: get(inputKey), expect: expectTop }];
    }
    return { pre: get(preKey), rows, multi: Boolean(stepText), split: false, ...base, overallExpect: stepText && !expectMerged ? expectTop : '' };
}

interface LineBlock {
    start: number;
    end: number;
}

interface FieldRange extends LineBlock {
    blocks: LineBlock[];
}

/** 顶层字段占据的行范围（含缩进续行）；同名字段写了几遍时 blocks 按文档序全部给出 */
function fieldRange(lines: string[], key: string): FieldRange | null {
    const heads: Array<{ i: number; key: string }> = [];
    for (let i = 0; i < lines.length; i += 1) {
        const m = FIELD_HEAD_START_RE.test(lines[i]) ? FIELD_HEAD_RE.exec(lines[i]) : null;
        if (m) heads.push({ i, key: normKey(m[1]) });
    }
    const blocks: LineBlock[] = [];
    heads.forEach((head, n) => {
        if (head.key !== key) return;
        let end = n + 1 < heads.length ? heads[n + 1].i : lines.length;
        while (end > head.i + 1 && !lines[end - 1].trim()) end -= 1; // 不吞字段间空行
        blocks.push({ start: head.i, end });
    });
    if (!blocks.length) return null;
    return { start: blocks[0].start, end: blocks[0].end, blocks };
}

/** 用新块替掉该字段的全部块：首块就地替换、其余整块删掉（从后往前动，保住下标） */
function writeFieldBlock(lines: string[], range: FieldRange, block: string[]): string[] {
    const out = [...lines];
    for (let i = range.blocks.length - 1; i >= 1; i -= 1) out.splice(range.blocks[i].start, range.blocks[i].end - range.blocks[i].start);
    return [...out.slice(0, range.blocks[0].start), ...block, ...out.slice(range.blocks[0].end)];
}

/** 值 → 字段块行：单行短值写成一行，多行/列表值写成字段头 + 续行（粗体形态续行不缩进、短横形态缩两格） */
function fieldBlock(key: string, value: string, form: FieldForm): string[] {
    const bold = form === 'bold';
    const head = bold ? `**${key}**: ` : `- ${key}：`;
    const indent = bold ? '' : '  ';
    const v = String(value ?? '').replace(/\r\n/g, '\n').replace(/\s+$/, '');
    if (!v) return [head.replace(/\s+$/, '')];
    const ls = v.split('\n');
    if (ls.length === 1 && !/^[-*\d]/.test(ls[0].trim())) return [head + ls[0].trim()];
    return [head.replace(/\s+$/, ''), ...ls.map((x) => (x.trim() ? indent + x.replace(/^\s+/, '') : ''))];
}

/** 把某步的 操作/预期 重拼成一行，分隔符沿用原行写法（→ 预期 / → / 全角冒号） */
function joinStep(n: string, orig: string, action: string, expect: string): string {
    const a = String(action ?? '').trim();
    const e = String(expect ?? '').trim();
    const m = /\s*→\s*预期[:：]?\s*/.exec(orig) ?? /\s*→\s*/.exec(orig);
    let sep = m ? m[0] : ' → 预期 ';
    if (!m) {
        const ci = orig.indexOf('：');
        if (ci > 0) sep = '：';
    }
    return `${n}. ${e ? a + sep + e : a}`;
}

/** 字段块内按「N.」切段（含各段续行）→ [{from, to}]（lines 下标，to 不含） */
function numberedSegments(lines: string[], range: FieldRange): LineBlock[] {
    const segments: LineBlock[] = [];
    for (const block of range.blocks) {
        for (let i = block.start + 1; i < block.end; i += 1) {
            if (/^\s*\d+[.、]/.test(lines[i])) segments.push({ start: i, end: i + 1 });
            else if (segments.length) segments[segments.length - 1].end = i + 1;
        }
    }
    return segments;
}

export type StepOp = 'insert' | 'delete' | 'move';
export const ONLY_ONE_STEP = 'ONLY_ONE';
export type StepOpResult = string | typeof ONLY_ONE_STEP | null;

export const NEW_STEP_TEXT = '（新步骤）';
export const NEW_EXPECT_TEXT = '（预期结果）';

function singleColumnStepOp(body: string, key: string, op: StepOp, idx: number | null, dir: number, newItem: string): StepOpResult {
    const lines = toLines(body);
    const range = fieldRange(lines, key);
    if (!range) return null;
    const segments = numberedSegments(lines, range);
    if (!segments.length) {
        // 有该字段但一项都还没写（新建用例的骨架就是这样）：Tab/Enter 要能落下第 1 项
        if (op !== 'insert') return null;
        const indent = bodyFieldForm(body) === 'bold' ? '' : '  ';
        return [...lines.slice(0, range.start + 1), `${indent}1. ${newItem}`, ...lines.slice(range.end)].join('\n');
    }
    const chunks = segments.map((seg) => lines.slice(seg.start, seg.end));
    if (op === 'insert') {
        const indent = (/^\s*/.exec(chunks[0][0]) ?? [''])[0];
        const at = idx == null || idx < 0 || idx >= chunks.length ? chunks.length : idx + 1;
        chunks.splice(at, 0, [`${indent}1. ${newItem}`]);
    } else if (op === 'delete') {
        if (idx == null || idx < 0 || idx >= chunks.length) return null;
        if (chunks.length <= 1) return ONLY_ONE_STEP;
        chunks.splice(idx, 1);
    } else if (op === 'move') {
        if (idx == null) return null;
        const j = idx + dir;
        if (idx < 0 || idx >= chunks.length || j < 0 || j >= chunks.length) return null;
        [chunks[idx], chunks[j]] = [chunks[j], chunks[idx]];
    } else {
        return null;
    }
    const rebuilt: string[] = [];
    chunks.forEach((chunk, i) => {
        chunk.forEach((line, k) => {
            rebuilt.push(k === 0 ? line.replace(/^(\s*)\d+([.、])/, `$1${i + 1}$2`) : line);
        });
    });
    return [...lines.slice(0, range.start + 1), ...rebuilt, ...lines.slice(range.end)].join('\n');
}

/**
 * 步骤行级操作：insert（在第 idx 步后插一步，idx=null 追加末尾）/ delete / move（dir=±1）。
 * 只在「步骤」字段块内动行并重排序号，块外字节原样保留；分列形态步骤与预期两列同动。
 * 正文没有「步骤」字段（单接口用例）返回 null；删到只剩一条返回 ONLY_ONE_STEP。
 */
export function applyStepOp(body: string, op: StepOp, idx: number | null, dir: number): StepOpResult {
    const det = parseSteps(body);
    if (det.split) {
        const first = singleColumnStepOp(body, det.stepKey, op, idx, dir, NEW_STEP_TEXT);
        if (first === ONLY_ONE_STEP || first == null) return first;
        const second = singleColumnStepOp(first, det.expectKey, op, idx, dir, NEW_EXPECT_TEXT);
        return second === ONLY_ONE_STEP || second == null ? first : second;
    }
    return singleColumnStepOp(body, det.stepKey, op, idx, dir, `${NEW_STEP_TEXT} → 预期：${NEW_EXPECT_TEXT}`);
}

/** 就地编辑的回写坐标（对应 qc-infra 节点上的 gateaiAacw 标记） */
export interface FieldMark {
    field: string;
    stepIndex?: number;
    /** row：分列形态的第 N 条编号项；action/expect：箭头形态步骤行内的 操作/预期；overall：场景级总预期；缺省：整字段 */
    part?: 'row' | 'action' | 'expect' | 'overall';
}

/** 就地编辑单个字段 → 回写正文：只重写目标字段（或目标步骤）所在行，其余字节原样保留 */
export function applyFieldEdit(body: string, mark: FieldMark, value: string): string {
    const lines = toLines(body);
    const form = bodyFieldForm(body);
    const stepIndex = mark.stepIndex ?? 0;
    if (mark.part === 'row') {
        const r0 = fieldRange(lines, mark.field);
        if (!r0) return lines.join('\n');
        const target = numberedSegments(lines, r0)[stepIndex];
        if (!target) return lines.join('\n');
        const chunk = lines.slice(target.start, target.end);
        const indent = (/^\s*/.exec(chunk[0]) ?? [''])[0];
        const n = (/^\s*(\d+)/.exec(chunk[0]) ?? [null, String(stepIndex + 1)])[1];
        const origText = chunk.map((x, i) => (i ? x.replace(/^\s+/, '') : x.replace(/^\s*\d+[.、]\s*/, ''))).join('\n');
        const next = reattachMarks(value, origText).split('\n').map((x, i) => (i ? `${indent}   ${x}` : `${indent}${n}. ${x}`));
        return [...lines.slice(0, target.start), ...next, ...lines.slice(target.end)].join('\n');
    }
    if (mark.part !== 'action' && mark.part !== 'expect') {
        const origValue = fieldValue(parseFields(lines.join('\n')), mark.field);
        const block = fieldBlock(mark.field, reattachMarks(value, origValue), form);
        const range = fieldRange(lines, mark.field);
        if (!range) return [...lines, ...block].join('\n');
        return writeFieldBlock(lines, range, block).join('\n');
    }
    const range = fieldRange(lines, mark.field);
    if (!range) return lines.join('\n');
    const target = numberedSegments(lines, range)[stepIndex];
    if (!target) return lines.join('\n');
    const chunk = lines.slice(target.start, target.end);
    const indent = (/^\s*/.exec(chunk[0]) ?? [''])[0];
    const text = chunk.map((x, i) => (i ? x.replace(/^\s+/, '') : x.replace(/^\s*\d+[.、]\s*/, ''))).join('\n');
    const n = (/^\s*(\d+)/.exec(chunk[0]) ?? [null, String(stepIndex + 1)])[1];
    const parts = text.split(/→\s*预期[:：]?\s*|→\s*/);
    let action = parts.length >= 2 ? parts[0].trim() : text.trim();
    let expect = parts.length >= 2 ? parts.slice(1).join(' → ').trim() : '';
    if (parts.length < 2) {
        const ci = text.indexOf('：');
        if (ci > 0 && ci < text.length - 1) {
            action = text.slice(0, ci).trim();
            expect = text.slice(ci + 1).trim();
        }
    }
    if (mark.part === 'expect') expect = reattachMarks(value, expect);
    else action = reattachMarks(value, action);
    const next = joinStep(n, text, action, expect).split('\n').map((x, i) => (i ? `${indent}   ${x}` : `${indent}${x}`));
    return [...lines.slice(0, target.start), ...next, ...lines.slice(target.end)].join('\n');
}

/** 删掉整个字段（含同名各块）；没有该字段原样返回 */
export function removeField(body: string, key: string): string {
    const lines = toLines(body);
    const range = fieldRange(lines, key);
    if (!range) return body;
    return writeFieldBlock(lines, range, []).join('\n');
}

/** 新用例正文骨架：照同模块既有用例的字段标签（形态跟文档走）；没有参照返回空串（服务端按邻居补骨架） */
export function newCaseBody(siblingBodies: string[]): string {
    const keys: string[] = [];
    for (const body of siblingBodies) {
        for (const field of parseFields(body)) {
            if (field.key && !keys.includes(field.key)) keys.push(field.key);
        }
    }
    if (!keys.length) return '';
    const bold = bodyFieldForm(siblingBodies.find((body) => body.trim()) ?? '') === 'bold';
    return keys.map((key) => (bold ? `**${key}**: ` : `- ${key}：`)).join('\n');
}

// ===== 用例状态 / 优先级（与 qc-infra 脑图页同表，判定按中文词、icon 只作展示）=====
// 颜色走设计 token（var(--token, 原色值兜底)），和需求 / BUG 页的 Tag 同一组色，深色模式跟随主题。

export interface CaseStatusDef {
    name: string;
    icon: string;
    color: string;
}

export const CASE_STATUS: CaseStatusDef[] = [
    { name: '通过', icon: '✅', color: 'var(--color-function-success, #16a34a)' },
    { name: '不通过', icon: '❌', color: 'var(--color-function-error, #dc2626)' },
    { name: '存疑', icon: '❓', color: 'var(--color-function-caution, #ca8a04)' },
    { name: '挂起', icon: '⏸️', color: 'var(--color-brand-primary, #2563eb)' },
    { name: '作废', icon: '⛔', color: 'var(--color-text-text-tertiary, #64748b)' },
    // 状态1~3 是 qc-infra 留给调用方的自定义色块，设计 token 里没有对应语义色：蓝色复用品牌色，紫 / 橙保留原色值
    { name: '状态1', icon: '🔵', color: 'var(--color-brand-primary, #2563eb)' },
    { name: '状态2', icon: '🟣', color: '#7c3aed' },
    { name: '状态3', icon: '🟠', color: '#ea580c' },
];

export const CASE_STATUS_FIELD = '用例状态';

/** 打标菜单只给有业务含义的五档；「状态1~3」是 qc-infra 留给调用方自定义的色块，文档里出现时仍能识别与筛选 */
export const CASE_STATUS_MENU: CaseStatusDef[] = CASE_STATUS.slice(0, 5);

const stripVariant = (text: string) => text.replace(/️/g, '');

/** 字段值 → 状态名：剥掉前导 icon 后整串相等才算命中（不做子串包含），认不出返回 '' */
export function caseStatusName(value: string | undefined | null): string {
    let text = stripVariant(String(value ?? '')).trim();
    for (const def of CASE_STATUS) {
        const icon = stripVariant(def.icon);
        if (icon && text.startsWith(icon)) {
            text = text.slice(icon.length).trim();
            break;
        }
    }
    return CASE_STATUS.some((def) => def.name === text) ? text : '';
}

export function caseStatusDef(name: string): CaseStatusDef | undefined {
    return CASE_STATUS.find((def) => def.name === name);
}

/**
 * 把状态写进正文：先清掉旧状态行（跳过代码围栏），再紧跟「类型」行之后插入（没有类型行落首行）；
 * def 为 null 只清不写。形态随正文（粗体 `**用例状态**: ` / 短横 `- 用例状态：`）。
 */
export function writeStatusLine(body: string, def: CaseStatusDef | null): string {
    const orig = String(body ?? '');
    const line = def
        ? (bodyFieldForm(body) === 'bold' ? `**用例状态**: ${def.icon} ${def.name}` : `- 用例状态：${def.icon} ${def.name}`)
        : '';
    if (!orig.trim()) return line;
    const out: string[] = [];
    let inFence = false;
    let at = -1;
    for (const ln of toLines(orig)) {
        if (ln.trimStart().startsWith('```')) {
            inFence = !inFence;
            out.push(ln);
            continue;
        }
        if (!inFence && STATUS_LINE_RE.test(ln)) continue;
        out.push(ln);
        if (!inFence && at < 0 && TYPE_LINE_RE.test(ln)) at = out.length;
    }
    if (!def) return out.join('\n');
    out.splice(at >= 0 ? at : 0, 0, line);
    return out.join('\n');
}

export interface CasePrioDef {
    name: 'P0' | 'P1' | 'P2' | 'P3';
    label: string;
}

export const CASE_PRIO: CasePrioDef[] = [
    { name: 'P0', label: '极高' },
    { name: 'P1', label: '高' },
    { name: 'P2', label: '中' },
    { name: 'P3', label: '低' },
];

/** 优先级色与 `Tag variant="priority"` 同一组 token（P0 红 / P1 橙 / P2 蓝 / P3 灰），节点角标与详情抽屉的等级标签都用它。 */
export const PRIO_COLORS: Record<string, string> = {
    P0: 'var(--tag-priority-p0-fg, #dc2626)',
    P1: 'var(--tag-priority-p1-fg, #ea580c)',
    P2: 'var(--tag-priority-p2-fg, #0284c7)',
    P3: 'var(--tag-priority-p3-fg, #64748b)',
};

/** 优先级原值 → 档（P0~P3）：与后端 caseimport.normalizePriority 同规则（截到首个空白/括注/分隔符，全角与 PO 容错） */
export function normalizePriority(level: string | undefined | null): CasePrioDef['name'] | '' {
    let s = String(level ?? '').trim();
    for (let i = 0; i < s.length; i += 1) {
        const ch = s[i];
        if (ch === ' ' || ch === '\t' || '（(【[、,，:：/|'.includes(ch)) {
            s = s.slice(0, i);
            break;
        }
    }
    s = s.toUpperCase().replace(/Ｐ/g, 'P').replace(/０/g, '0').replace(/１/g, '1').replace(/２/g, '2').replace(/３/g, '3').replace(/ /g, '');
    if (s.startsWith('PO')) s = `P0${s.slice(2)}`;
    return s === 'P0' || s === 'P1' || s === 'P2' || s === 'P3' ? s : '';
}

// ===== 正文 → 结构化字段（本地改正文后刷新 data，与后端解析同口径） =====

export function deriveMdCaseData(data: CaseData, raw: string): CaseData {
    const fields = parseFields(raw);
    const det = parseSteps(raw);
    const special = new Set(['优先级', '类型', det.preKey, det.stepKey, det.expectKey, det.inputKey]);
    const next: CaseData = {
        ...data,
        level: fieldValue(fields, '优先级'),
        test_type: fieldValue(fields, '类型') || fieldValue(fields, '覆盖维度') || data.test_type,
        precondition: det.pre,
        steps: det.rows.map((row) => ({ sid: '', step: row.action, expected: row.expect })),
        custom_fields: {},
    };
    for (const field of fields) {
        if (!special.has(field.key) && !(field.key in next.custom_fields)) next.custom_fields[field.key] = fieldValue(fields, field.key);
    }
    return next;
}

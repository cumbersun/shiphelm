import type { Requirement } from '@/types/requirementWorkflow';
import { createState, type Material, type NodeDefinition, type Result, type StepID, type WorkflowState } from './model';
import { REQUIREMENT_REVIEW_TYPES, REQUIREMENT_REVIEW_COMPLEXITIES, REQUIREMENT_REVIEW_PRIORITIES, REQUIREMENT_REVIEW_CLIENT_TYPES } from '../requirement-lifecycle/work-item-execution-v5/requirementInfoReviewModel';

// Replace this configuration source when the Workflow team publishes its schema.
// Business views consume NodeDefinition, not editor node IDs or display titles.
export const mockDefinition: NodeDefinition[] = [
    { id: 'info', kind: 'form-review', title: '核对需求基本信息', agent: '需求核对助手', goal: '核对需求范围与必要信息，逐项确认后开始设计。', skills: ['需求信息核对'] },
    { id: 'context', kind: 'references', title: '检索上下文', agent: '上下文检索助手', goal: '整理业务规则、历史需求和产品文档，确认本轮方案的依据。', skills: ['上下文检索'] },
    { id: 'solution', kind: 'artifacts', title: '编写需求方案', agent: 'PRD 撰写助手', goal: '基于已确认的需求与资料编写方案，可多轮补充或直接编辑。', skills: ['需求方案设计'] },
    { id: 'collaboration', kind: 'form-review', title: '识别协作方', agent: '协作分析助手', goal: '确认六项协作事项，保留你的最终选择，不自动派单。', skills: ['协作事项分析'] },
    { id: 'delivery', kind: 'delivery', title: '提交评审材料', agent: '材料整理助手', goal: '选择本轮交付的材料与版本，确认后完成本轮模拟流程。', skills: ['材料整理'] },
];
export const infoOptions: Record<string, readonly string[]> = {
    priority: REQUIREMENT_REVIEW_PRIORITIES, complexity: REQUIREMENT_REVIEW_COMPLEXITIES,
    category: REQUIREMENT_REVIEW_TYPES, clients: REQUIREMENT_REVIEW_CLIENT_TYPES,
    module: ['需求管理', '任务执行', 'Workflow', '项目空间', '其他'],
};
export const collaborationSuggestions: Record<string, { values: string[]; reason: string }> = {
    宣发: { values: ['否'], reason: '示例：内部流程优化，暂无面向外部用户的宣传需求。' },
    'TS 通知形式': { values: ['帮助中心文档'], reason: '示例：操作流程有调整，建议更新使用说明。' },
    'SEO 验收': { values: ['否'], reason: '示例：未新增公开页面或修改搜索索引。' },
    '风控验收': { values: ['否'], reason: '示例：不涉及交易风险规则与异常拦截策略。' },
    '安全验收': { values: ['是'], reason: '示例：涉及执行权限与资料访问，需要核对权限边界。' },
    'GatePay 对外变更': { values: ['不涉及'], reason: '示例：没有支付接口或商家接入变更。' },
};
export function seedFromRequirement(req: Requirement): WorkflowState {
    const date = req.proposedAt ? new Date(req.proposedAt < 1e12 ? req.proposedAt * 1000 : req.proposedAt) : undefined;
    return createState({
        title: req.title, description: req.description?.replace(/<[^>]*>/g, ' ').replace(/&nbsp;/g, ' ').trim() || '',
        proposer: req.actualProposer || '', date: date && Number.isFinite(date.getTime()) ? `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}` : '',
        priority: req.priority || '', module: '', clients: (req.infoReviewClientTypes ?? []).join(','),
        complexity: req.infoReviewComplexity || '', category: req.infoReviewRequirementType || '', project: req.projectName || '', business: req.businessName || '', collaborators: '',
    });
}
function reference(id: string, name: string, category: Material['category'], body: string, read: Material['read'] = 'ready'): Material {
    return { id, name, category, nodeId: 'context', version: 1, body, format: 'markdown', group: 'reference', origin: 'search', read };
}
const escapeHTML = (value: string) => value.replace(/[&<>"']/g, (ch) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch]!));
export function mockResult(state: WorkflowState, id: StepID, prompt: string): Result {
    if (id === 'info') return { text: '已完成本轮模拟核对。右侧展示了可采纳的建议；提出人、日期等事实信息仍由你核实。请补齐必填项，再点击“下一步”。', suggestions: { title: state.info.title, priority: state.info.priority || 'P2', module: state.info.module || 'Workflow', clients: state.info.clients || 'web', complexity: state.info.complexity || 'L2', category: state.info.category || 'AI/网关/成本中心/内部工具' } };
    if (id === 'context') return { text: '已整理三类示例资料，可在右侧预览、排除或补充文档。读取失败的资料可单独重试；重新检索会保留手动添加和排除记录。', references: [
        reference('rule', '任务执行与确认规则（示例）', '业务规则', '# 任务执行与确认\n\nAI 输出结束后由经办人明确确认。交付材料仅包含本轮勾选的版本。'),
        reference('history', '历史需求：方案交付流程（示例）', '历史需求', '# 历史方案\n\n记录需求方案的编写、版本管理与评审材料整理流程，供本轮设计参考。'),
        reference('guide', '需求设计操作指南（示例）', '产品文档', '# 操作指南\n\n逐项核对信息，保留文档版本与确认记录。', 'failed'),
    ] };
    if (id === 'solution') {
        const previous = state.artifacts.find((m) => m.id === 'prd');
        const refs = state.references.filter((m) => !m.excluded && m.read === 'ready');
        const body = previous ? `${previous.body}\n\n## 本轮补充\n\n${prompt}\n\n以上为模拟修订，请核对后确认。` : `# ${state.info.title}\n\n> 模拟方案，用于验证页面交互。\n\n## 背景与目标\n\n${state.info.description}\n\n## 范围\n\n- 按步骤核对信息与方案。\n- 人工确认重要业务决策。\n- 保留材料版本和历史交付。\n\n## 使用流程\n\n核对基本信息 → 检索上下文 → 编写方案 → 识别协作方 → 提交材料。\n\n## 验收要点\n\n1. 前序未确认时不能推进。\n2. 修改方案后重新确认受影响的步骤。\n3. 仅提交选中的材料版本。\n\n## 参考资料\n\n${refs.map((m) => `- ${m.name} v${m.version}`).join('\n') || '暂无已读取资料。'}`;
        return { text: '已生成本轮模拟 PRD 与 HTML 交互草稿。可在文档菜单中预览、编辑、下载或查看版本，也可以继续补充修改意见。“好的”等回复不会自动推进，请在核对后点击右侧下一步。', artifacts: [
            { id: 'prd', nodeId: 'solution', name: '需求方案.md', version: 1, body, sources: structuredClone(refs), format: 'markdown', group: 'output', origin: 'generated', read: 'ready' },
            { id: 'prototype', nodeId: 'solution', name: '交互草稿.html', version: 1, body: `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>交互草稿</title><body style="font:14px/1.8 system-ui;padding:32px"><small>交互草稿 · 非正式 UI 交付</small><h1>${escapeHTML(state.info.title)}</h1><p>${escapeHTML(state.info.description)}</p><ol>${mockDefinition.map((n) => `<li>${n.title}</li>`).join('')}</ol><p>此页面为模拟产物，不执行真实操作。</p></body></html>`, format: 'html', group: 'output', origin: 'generated', read: 'ready' },
        ] };
    }
    if (id === 'collaboration') return { text: '已生成六项模拟协作建议。请逐项采纳或自行选择，风控与安全分别核对；你的最终选择为准，不会自动派单。' };
    return { text: '请在右侧选择本轮交付的材料，再核对文件名和版本。此处仅演示完成流程，不会修改真实任务状态或同步文档。' };
}

import { useState } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { WorkflowOutputsConfig } from './WorkflowOutputsConfig';
import { getWorkflowOutputs, normalizeFileOutputs, changeWorkflowOutputType } from './workflowOutputs';
import { createAbeeWorkflow } from './workflowScenario';
import type { WorkflowNode, WorkflowOutputDeclaration } from './workflowTypes';
const api = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
const initial = { id: 'step', type: 'agent', outputTypes: ['MARKDOWN', 'JSON'] } as WorkflowNode;
function Harness({ initialNode = initial, formConfiguredSeparately = false }: { initialNode?: WorkflowNode; formConfiguredSeparately?: boolean }) {
    const [node, setNode] = useState({ ...initialNode, outputs: getWorkflowOutputs(initialNode) });
    return <><WorkflowOutputsConfig node={node} formConfiguredSeparately={formConfiguredSeparately} onChange={(patch) => setNode({ ...node, ...patch })} /><output data-testid="node">{JSON.stringify(node)}</output></>;
}
beforeEach(() => api.post.mockReset());
function expandOutputAdvanced() {
    const summary = within(screen.getByRole('dialog')).getByText('高级设置');
    const details = summary.closest('details')!;
    if (!details.open) fireEvent.click(summary);
    return details;
}
describe('产物配置弹窗', () => {
    it('取消不修改配置，保存名称、产物规则和必填状态保留标识', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '未保存' } });
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0].name).toBe('Markdown');
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '调研报告' } });
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物规则'), { target: { value: '说明结论和依据' } });
        expandOutputAdvanced();
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toMatchObject({ id: 'markdown', name: '调研报告', instructions: '说明结论和依据', required: false });
        expect(api.post).not.toHaveBeenCalled();
    });
    it('非法 JSON Schema 保持弹窗打开，修正后保存', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        expandOutputAdvanced();
        fireEvent.change(screen.getByLabelText('JSON 结构'), { target: { value: '{"type":"object","$ref":"url"}' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(screen.getByRole('alert').textContent).toContain('不支持');
        fireEvent.change(screen.getByLabelText('JSON 结构'), { target: { value: '{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"]}' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[1].jsonSchema.required).toEqual(['summary']);
    });
    it('示例只调用只读校验接口，结构错误不发请求，返回失败可修正重试', async () => {
        api.post.mockRejectedValueOnce(new Error('type mismatch')).mockResolvedValueOnce({});
        render(<Harness />);
        fireEvent.click(screen.getByText('高级设置'));
        fireEvent.click(screen.getByRole('button', { name: '校验输出示例' }));
        fireEvent.change(screen.getByLabelText('返回结果'), { target: { value: '{}' } });
        fireEvent.click(screen.getByRole('button', { name: '校验结果' }));
        expect(api.post).not.toHaveBeenCalled();
        fireEvent.change(screen.getByLabelText('返回结果'), { target: { value: JSON.stringify({ results: [{ outputId: 'json', type: 'JSON', data: {} }] }) } });
        fireEvent.click(screen.getByRole('button', { name: '校验结果' }));
        await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('type mismatch'));
        expect(api.post).toHaveBeenCalledWith('/api/workflows/output-contract:validate', expect.objectContaining({ node: expect.objectContaining({ id: 'step', outputs: expect.any(Array) }), results: [{ outputId: 'json', type: 'JSON', data: {} }] }));
        fireEvent.click(screen.getByRole('button', { name: '校验结果' }));
        await waitFor(() => expect(within(screen.getByRole('dialog')).getByRole('status').textContent).toContain('校验通过'));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual(getWorkflowOutputs(initial));
    });
});

describe('Abee 契约配置', () => {
    it('将文档改为材料集合，不改变声明标识，并生成版本示例', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物' }));
        expandOutputAdvanced();
        expect(screen.queryByLabelText('返回内容')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toEqual(changeWorkflowOutputType(getWorkflowOutputs(initial)[0], 'FILE'));
        fireEvent.click(screen.getByText('高级设置'));
        fireEvent.click(screen.getByRole('button', { name: '校验输出示例' }));
        const results = JSON.parse((screen.getByLabelText('返回结果') as HTMLTextAreaElement).value).results;
        expect(results[0]).toMatchObject({ type: 'FILE', materials: [{ localFileRef: { relativePath: 'docs/plan.扩展名' } }] });
        expect(results[0].content).toBeUndefined();
    });
    it('JSON 可选上下文与评审展示，材料模式不持久化 JSON Schema', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        fireEvent.change(screen.getByLabelText('展示方式'), { target: { value: 'REVIEW_MATERIALS' } });
        expect(screen.queryByLabelText('JSON 结构')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        const output = JSON.parse(screen.getByTestId('node').textContent!).outputs[1];
        expect(output).toMatchObject({ id: 'json', presentation: 'REVIEW_MATERIALS', delivery: 'MATERIALS' });
        expect(output.jsonSchema).toBeUndefined();
        expect(api.post).not.toHaveBeenCalled();
    });
    it('步骤确认单独保存，取消丢弃，配置和移除不写业务数据', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '提交最终评审材料' } });
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toBeUndefined();
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '' } });
        fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
        expect(screen.getByRole('alert').textContent).toContain('步骤确认');
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认材料并完成' } });
        fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toEqual({ mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认材料并完成' });
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual(getWorkflowOutputs(initial));
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        fireEvent.click(screen.getByRole('button', { name: '移除提交动作' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toBeUndefined();
        expect(api.post).not.toHaveBeenCalled();
    });
});

it('adds and removes independent Markdown outputs without changing existing IDs', () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
    fireEvent.change(screen.getByLabelText('产物类型 3'), { target: { value: 'FILE' } });
    let outputs = JSON.parse(screen.getByTestId('node').textContent!).outputs;
    expect(outputs.map((output: { id: string }) => output.id)).toEqual(['markdown', 'json', 'file_2']);
    fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 文件 产物 2' }));
    fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '评审包' } });
    fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
    outputs = JSON.parse(screen.getByTestId('node').textContent!).outputs;
    expect(outputs[2]).toMatchObject({ id: 'file_2', name: '评审包', required: false });
    fireEvent.click(screen.getByRole('button', { name: '移除产物 Markdown' }));
    expect(JSON.parse(screen.getByTestId('node').textContent!).outputs.map((output: { id: string }) => output.id)).toEqual(['json', 'file_2']);
    expect(api.post).not.toHaveBeenCalled();
});

it('saves a business action independently of its button label and supports context rules', () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
    fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'COMPLETE_TASK' } });
    fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '完成' } });
    fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
    expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toMatchObject({ action: 'COMPLETE_TASK', actionLabel: '完成' });
    fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
    fireEvent.change(screen.getByLabelText('展示方式'), { target: { value: 'CONTEXT_LIST' } });
    expandOutputAdvanced();
    expect(screen.getByLabelText('上下文分类')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
    expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[1].contextConfig).toMatchObject({ allowExclude: true, requireReason: true, requireVerifiedForCitation: true });
});

describe('简化表单配置入口', () => {
    const formNode = {
        ...initial,
        outputTypes: ['FORM', 'MARKDOWN', 'JSON'],
        outputs: [
            { id: 'basic_form_v2', type: 'FORM', name: '基本信息表单', required: true, presentation: 'FORM', delivery: 'INLINE' },
            { id: 'collaboration_note', type: 'MARKDOWN', name: '协作说明', required: false },
            { id: 'review_package', type: 'JSON', name: '评审包', required: true, presentation: 'REVIEW_MATERIALS', delivery: 'MATERIALS' },
        ],
        stepGate: { mode: 'USER_CONFIRM', action: 'SAVE_BASIC_INFO', actionLabel: '保存并继续' },
    } as WorkflowNode;

    it('统一表单入口保留每条产物编辑，避免重复提交动作入口', () => {
        render(<Harness initialNode={formNode} formConfiguredSeparately />);
        expect(screen.getByRole('button', { name: '配置 字段表单 产物' })).toBeTruthy();
        expect((screen.getByLabelText('产物名称 1') as HTMLInputElement).value).toBe('基本信息表单');
        expect(screen.queryByRole('article', { name: '步骤确认' })).toBeNull();
        expect(screen.queryByRole('button', { name: '配置提交动作' })).toBeNull();
        expect((screen.getByLabelText('产物名称 2') as HTMLInputElement).value).toBe('协作说明');
        expect((screen.getByLabelText('产物名称 3') as HTMLInputElement).value).toBe('评审包');
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物规则'), { target: { value: '补充协作背景' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        const saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputs.map((output: { id: string }) => output.id)).toEqual(['basic_form_v2', 'collaboration_note', 'review_package']);
        expect(saved.outputs[0]).toEqual(formNode.outputs![0]);
        expect(saved.outputs[1].instructions).toBe('补充协作背景');
        expect(saved.outputs[2]).toEqual(formNode.outputs![2]);
        expect(saved.stepGate).toEqual(formNode.stepGate);
        expect(api.post).not.toHaveBeenCalled();
    });

    it('仅表单时展示类型名称和规则，默认调用仍保留独立提交入口', () => {
        const onlyForm = { ...formNode, outputTypes: ['FORM'], outputs: [formNode.outputs![0]] } as WorkflowNode;
        const { container, rerender } = render(<WorkflowOutputsConfig node={onlyForm} formConfiguredSeparately onChange={vi.fn()} />);
        expect(screen.getByLabelText('产物类型 1')).toBeTruthy();
        expect(screen.getByLabelText('产物名称 1')).toBeTruthy();
        expect(screen.getByLabelText('产物规则 1')).toBeTruthy();
        expect(container.querySelector('.workflow-form-actions')).toBeNull();
        expect(screen.queryByRole('button', { name: '配置提交动作' })).toBeNull();
        rerender(<WorkflowOutputsConfig node={onlyForm} onChange={vi.fn()} />);
        expect(screen.getByRole('button', { name: '配置 字段表单 产物' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '配置提交动作' })).toBeTruthy();
    });

    it('高级设置默认折叠，展开后校验仍提交完整的表单和材料契约', async () => {
        api.post.mockResolvedValueOnce({});
        render(<Harness initialNode={formNode} formConfiguredSeparately />);
        const advanced = screen.getByText('高级设置').closest('details')!;
        expect(advanced.open).toBe(false);
        expect(screen.getByRole('button', { name: '校验输出示例' }).closest('details')).toBe(advanced);
        fireEvent.click(screen.getByText('高级设置'));
        expect(advanced.open).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '校验输出示例' }));
        fireEvent.click(screen.getByRole('button', { name: '校验结果' }));
        await waitFor(() => expect(within(screen.getByRole('dialog')).getByRole('status').textContent).toContain('校验通过'));
        const payload = api.post.mock.calls[0][1];
        expect(payload.node.outputs).toEqual(normalizeFileOutputs(formNode).outputs);
        expect(payload.node.stepGate).toEqual(formNode.stepGate);
        expect(payload.results.map((result: { outputId: string }) => result.outputId)).toEqual(['basic_form_v2', 'collaboration_note', 'review_package']);
        expect(payload.results[2].materials).toHaveLength(2);
        expect(JSON.parse(screen.getByTestId('node').textContent!)).toMatchObject({ outputs: formNode.outputs, stepGate: formNode.stepGate });
    });
});

describe('各类产物默认展示业务配置', () => {
    it.each([
        { type: 'TEXT', label: '文本', name: '核对说明' },
        { type: 'MARKDOWN', label: 'Markdown', name: 'PRD 文档' },
        { type: 'HTML', label: 'HTML', name: '交互原型' },
    ] as const)('$label 只展示名称和产物规则，收起高级设置也保留原有材料契约', ({ type, label, name }) => {
        const declaration: WorkflowOutputDeclaration = {
            id: `${type.toLowerCase()}_existing`, type, name, instructions: '说明已有方案和使用范围',
            required: false, delivery: 'MATERIALS', presentation: 'DOCUMENT',
        };
        render(<Harness initialNode={{ ...initial, outputTypes: [type], outputs: [declaration] }} />);
        const card = screen.getByRole('article', { name: '产物 1' });
        expect((within(card).getByLabelText('产物规则 1') as HTMLTextAreaElement).value).toBe('说明已有方案和使用范围');
        expect(within(card).queryByText(/结果标识|必须返回|可选返回|直接返回内容|多文件/)).toBeNull();
        expect(card.textContent).not.toContain(declaration.id);
        fireEvent.click(screen.getByRole('button', { name: `配置 ${['TEXT', 'MARKDOWN', 'HTML'].includes(type) ? '文件' : label} 产物` }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByLabelText('产物名称')).toBeTruthy();
        expect(within(dialog).getByLabelText('产物规则')).toBeTruthy();
        expect(within(dialog).queryByLabelText('展示方式')).toBeNull();
        expect(within(dialog).queryByLabelText('展示方式')).toBeNull();
        const advanced = within(dialog).getByText('高级设置').closest('details')!;
        expect(advanced.open).toBe(false);
        expect(within(dialog).getByRole('switch', { name: '必须返回' }).closest('details')).toBe(advanced);
        if (['TEXT', 'MARKDOWN', 'HTML'].includes(type)) expect(within(dialog).queryByLabelText('返回内容')).toBeNull();
        else expect(within(dialog).getByLabelText('返回内容').closest('details')).toBe(advanced);
        expect(within(advanced).getByText(new RegExp(declaration.id))).toBeTruthy();
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: `${name}更新` } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toEqual({ ...(['TEXT', 'MARKDOWN', 'HTML'].includes(type) ? changeWorkflowOutputType(declaration, 'FILE') : declaration), name: `${name}更新` });
        expect(api.post).not.toHaveBeenCalled();
    });

    const jsonDeclarations: WorkflowOutputDeclaration[] = [
        { id: 'summary_data', type: 'JSON', name: '结构化结果', required: false, presentation: 'STRUCTURED', delivery: 'INLINE', jsonSchema: { type: 'object', properties: { count: { type: 'integer' } }, required: ['count'], additionalProperties: false } },
        { id: 'context_candidates', type: 'JSON', name: '上下文候选', required: true, presentation: 'CONTEXT_LIST', delivery: 'MATERIALS', contextConfig: { categories: ['HISTORICAL_REQUIREMENT'], requireReason: false, allowExclude: false, requireVerifiedForCitation: true } },
        { id: 'review_documents', type: 'JSON', name: '评审资料', required: false, presentation: 'REVIEW_MATERIALS', delivery: 'MATERIALS', reviewConfig: { sources: ['CONTEXT'], finalSelection: 'USER_SELECT', allowEmptyFinalSelection: false } },
    ];
    it.each(jsonDeclarations)('$presentation 的 JSON 默认保留用途，保存名称不会重置 Schema 或材料规则', (declaration) => {
        render(<Harness initialNode={{ ...initial, outputTypes: ['JSON'], outputs: [declaration] }} />);
        const card = screen.getByRole('article', { name: '产物 1' });
        expect(within(card).queryByText(/结果标识|必须返回|可选返回|直接返回内容|多文件/)).toBeNull();
        const purpose = declaration.presentation === 'STRUCTURED' ? '结构化数据' : declaration.presentation === 'CONTEXT_LIST' ? '上下文列表' : '评审材料列表';
        expect(within(card).getByText(purpose)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        expect((screen.getByLabelText('展示方式') as HTMLSelectElement).value).toBe(declaration.presentation);
        expect(screen.getByLabelText('产物用途')).toBeTruthy();
        const advanced = within(screen.getByRole('dialog')).getByText('高级设置').closest('details')!;
        expect(advanced.open).toBe(false);
        const advancedField = declaration.presentation === 'STRUCTURED' ? 'JSON 结构' : declaration.presentation === 'CONTEXT_LIST' ? '上下文分类' : '评审材料来源';
        expect(screen.getByLabelText(advancedField).closest('details')).toBe(advanced);
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: `${declaration.name}更新` } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toEqual({ ...declaration, usage: 'REFERENCE', name: `${declaration.name}更新` });
        expect(api.post).not.toHaveBeenCalled();
    });

    it('旧 JSON 声明修改名称保留 delivery、presentation 和 Schema 的缺省状态', () => {
        const declaration: WorkflowOutputDeclaration = { id: 'legacy_json', type: 'JSON', name: '旧数据', required: true };
        render(<Harness initialNode={{ ...initial, outputTypes: ['JSON'], outputs: [declaration] }} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        expect((screen.getByLabelText('展示方式') as HTMLSelectElement).value).toBe('STRUCTURED');
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '更新数据名称' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toEqual({ ...declaration, usage: 'REFERENCE', name: '更新数据名称' });
        expect(api.post).not.toHaveBeenCalled();
    });

    it('重复选择同一用途不会重置已有上下文分类或关闭的规则', () => {
        const declaration = jsonDeclarations[1];
        render(<Harness initialNode={{ ...initial, outputTypes: ['JSON'], outputs: [declaration] }} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        fireEvent.change(screen.getByLabelText('展示方式'), { target: { value: 'CONTEXT_LIST' } });
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '保留已有上下文' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toEqual({ ...declaration, usage: 'REFERENCE', name: '保留已有上下文' });
        expect(api.post).not.toHaveBeenCalled();
    });

    it('JSON 用途显式切换后保留标识，应用对应规则并保留结构校验', () => {
        render(<Harness initialNode={{ ...initial, outputTypes: ['JSON'], outputs: [jsonDeclarations[0]] }} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        fireEvent.change(screen.getByLabelText('展示方式'), { target: { value: 'CONTEXT_LIST' } });
        expandOutputAdvanced();
        fireEvent.click(screen.getByRole('switch', { name: '允许排除上下文' }));
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        let saved = JSON.parse(screen.getByTestId('node').textContent!).outputs[0];
        expect(saved).toMatchObject({ id: 'summary_data', required: false, presentation: 'CONTEXT_LIST', delivery: 'MATERIALS', contextConfig: { allowExclude: false, requireReason: true, requireVerifiedForCitation: true } });
        expect(saved.jsonSchema).toBeUndefined();
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        fireEvent.change(screen.getByLabelText('展示方式'), { target: { value: 'STRUCTURED' } });
        expandOutputAdvanced();
        fireEvent.change(screen.getByLabelText('JSON 结构'), { target: { value: '{"type":"array","items":{"type":"string"}}' } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(screen.getByRole('alert').textContent).toContain('根类型');
        const schema = { type: 'object', properties: { approved: { type: 'boolean' } }, required: ['approved'] };
        fireEvent.change(screen.getByLabelText('JSON 结构'), { target: { value: JSON.stringify(schema) } });
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        saved = JSON.parse(screen.getByTestId('node').textContent!).outputs[0];
        expect(saved).toMatchObject({ id: 'summary_data', presentation: 'STRUCTURED', delivery: 'INLINE', jsonSchema: schema });
        expect(saved.contextConfig).toBeUndefined();
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        fireEvent.change(screen.getByLabelText('展示方式'), { target: { value: 'REVIEW_MATERIALS' } });
        expandOutputAdvanced();
        fireEvent.click(screen.getByRole('switch', { name: '允许零终态材料完成' }));
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        saved = JSON.parse(screen.getByTestId('node').textContent!).outputs[0];
        expect(saved).toMatchObject({ id: 'summary_data', required: false, presentation: 'REVIEW_MATERIALS', delivery: 'MATERIALS', reviewConfig: { sources: ['GENERATED', 'CONTEXT'], finalSelection: 'USER_SELECT', allowEmptyFinalSelection: false } });
        expect(saved.contextConfig).toBeUndefined();
        expect(saved.jsonSchema).toBeUndefined();
        expect(api.post).not.toHaveBeenCalled();
    });

    it('高级规则修改后取消，保持原有用途、交付和规则不变', () => {
        render(<Harness initialNode={{ ...initial, outputTypes: ['JSON'], outputs: [jsonDeclarations[1]] }} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        expandOutputAdvanced();
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        fireEvent.click(screen.getByRole('switch', { name: '允许排除上下文' }));
        fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物名称'), { target: { value: '未保存的上下文' } });
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual([jsonDeclarations[1]]);
        expect(api.post).not.toHaveBeenCalled();
    });
});

describe('节点提交设置', () => {
    it('多产物共用一个提交动作入口，打开和取消不会自动写入动作', () => {
        const onChange = vi.fn();
        render(<WorkflowOutputsConfig node={{ ...initial, outputTypes: ['TEXT', 'MARKDOWN', 'HTML', 'JSON'] }} onChange={onChange} />);
        expect(screen.getAllByRole('button', { name: '配置提交动作' })).toHaveLength(1);
        expect(screen.queryByRole('article', { name: '步骤确认' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        expect(screen.getByRole('dialog').textContent).toContain('提交设置');
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('CONFIRM_OUTPUTS');
        expect(onChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(onChange).not.toHaveBeenCalled();
        expect(api.post).not.toHaveBeenCalled();
    });

    it.each(createAbeeWorkflow().nodes.filter((node) => ['CONTEXT', 'PLAN', 'REVIEW'].includes(node.scenarioStep ?? '')))('Abee $scenarioStep 的动作可修改和移除，不恢复模板配置', (templateNode) => {
        render(<Harness initialNode={templateNode} />);
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).disabled).toBe(false);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe(templateNode.stepGate!.action);
        expect(screen.getByRole('button', { name: '移除提交动作' })).toBeTruthy();
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'CONFIRM_OUTPUTS' } });
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认本步并继续' } });
        fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
        const saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.stepGate).toEqual({ ...templateNode.stepGate, action: 'CONFIRM_OUTPUTS', actionLabel: '确认本步并继续' });
        expect(saved.outputs).toEqual(templateNode.outputs);
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        fireEvent.click(screen.getByRole('button', { name: '移除提交动作' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toBeUndefined();
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toBeUndefined();
        expect(api.post).not.toHaveBeenCalled();
    });

    it('Abee 必需产物可切换为可选，取消修改后保持当前声明', () => {
        const templateNode = createAbeeWorkflow().nodes.find((node) => node.scenarioStep === 'CONTEXT')!;
        render(<Harness initialNode={templateNode} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        expect((screen.getByLabelText('展示方式') as HTMLSelectElement).disabled).toBe(false);
        expandOutputAdvanced();
        const required = screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement;
        expect(required.disabled).toBe(false);
        expect(required.checked).toBe(true);
        fireEvent.click(required);
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        const expected = normalizeFileOutputs(templateNode).outputs!.map((output) => ({ ...output, usage: 'REFERENCE', required: false }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual(expected);
        fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
        expandOutputAdvanced();
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual(expected);
        expect(api.post).not.toHaveBeenCalled();
    });

    it.each(createAbeeWorkflow().nodes.filter((node) => ['BASIC_INFO', 'COLLABORATION'].includes(node.scenarioStep ?? '')))('Abee $scenarioStep 的表单产物允许调整必须返回，字段目录保持不变', (templateNode) => {
        render(<Harness initialNode={templateNode} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 字段表单 产物' }));
        expandOutputAdvanced();
        const required = screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement;
        expect(required.disabled).toBe(false);
        expect(required.checked).toBe(true);
        fireEvent.click(required);
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        const saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputs).toEqual(normalizeFileOutputs(templateNode).outputs!.map((output) => output.type === 'FORM' ? { ...output, required: false } : output));
        expect(saved.outputSchema).toEqual(templateNode.outputSchema);
        expect(api.post).not.toHaveBeenCalled();
    });

    it('Abee 原型、新增产物和 PRD 均可调整必须返回', () => {
        const templateNode = createAbeeWorkflow().nodes.find((node) => node.scenarioStep === 'PLAN')!;
        render(<Harness initialNode={templateNode} />);
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 交互原型' }));
        expandOutputAdvanced();
        let required = screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement;
        expect(required.disabled).toBe(false);
        expect(required.checked).toBe(false);
        fireEvent.click(required);
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[1]).toEqual({ ...normalizeFileOutputs(templateNode).outputs![1], required: true });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物类型 3'), { target: { value: 'FILE' } });
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 文件 产物 2' }));
        expandOutputAdvanced();
        required = screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement;
        expect(required.disabled).toBe(false);
        fireEvent.click(required);
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        const saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputs[2]).toMatchObject({ id: 'file_2', type: 'FILE', required: true });
        expect(saved.outputs[0]).toEqual(normalizeFileOutputs(templateNode).outputs![0]);
        expect(saved.stepGate).toEqual(templateNode.stepGate);
        fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 需求方案 PRD' }));
        expandOutputAdvanced();
        expect((screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement).disabled).toBe(false);
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0]).toEqual({ ...normalizeFileOutputs(templateNode).outputs![0], required: false });
        expect(api.post).not.toHaveBeenCalled();
    });

    it.each(['MISSING', 'CUSTOM'] as const)('Abee 节点已有动作 %s 时显示并保存当前配置', (storedAction) => {
        const templateNode = createAbeeWorkflow().nodes.find((node) => node.scenarioStep === 'PLAN')!;
        templateNode.stepGate = storedAction === 'MISSING' ? undefined : { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '自定义确认' };
        render(<Harness initialNode={templateNode} />);
        const actionCard = screen.getByRole('article', { name: '提交设置' });
        expect(within(actionCard).getByText(storedAction === 'MISSING' ? '未设置' : '确认产物')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).disabled).toBe(false);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('CONFIRM_OUTPUTS');
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toEqual(templateNode.stepGate);
        if (templateNode.stepGate) {
            fireEvent.click(screen.getByRole('button', { name: '配置提交动作' }));
            fireEvent.click(screen.getByRole('button', { name: '保存提交设置' }));
            expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toEqual(templateNode.stepGate);
        }
        expect(api.post).not.toHaveBeenCalled();
    });
});

describe('按条配置执行节点产物', () => {
    const textNode = { id: 'execution', type: 'agent', nodeCategory: 'EXECUTION', outputType: 'FILE', outputTypes: ['FILE'], outputs: [{ id: 'stable_text', type: 'FILE', name: '摘要', instructions: '概述关键结论', required: true }] } as WorkflowNode;

    it('同类型可添加多条，名称与规则独立编辑且删除保留其余条目的标识', () => {
        render(<Harness initialNode={textNode} />);
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).multiple).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        expect((screen.getByLabelText('产物类型 2') as HTMLSelectElement).value).toBe('FILE');
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '结论摘要' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '提炼三点结论' } });
        fireEvent.change(screen.getByLabelText('产物名称 2'), { target: { value: '实施明细' } });
        fireEvent.change(screen.getByLabelText('产物规则 2'), { target: { value: '逐项说明实施步骤' } });
        const saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputs).toEqual([
            { ...normalizeFileOutputs(textNode).outputs![0], name: '结论摘要', instructions: '提炼三点结论' },
            expect.objectContaining({ type: 'FILE', name: '实施明细', instructions: '逐项说明实施步骤', required: false }),
        ]);
        expect(saved.outputTypes).toEqual(['FILE']);
        expect(saved.outputType).toBe('FILE');
        expect(saved.outputs[0].id).not.toBe(saved.outputs[1].id);
        fireEvent.click(screen.getByRole('button', { name: '移除产物 结论摘要' }));
        const remaining = JSON.parse(screen.getByTestId('node').textContent!);
        expect(remaining.outputs).toEqual([saved.outputs[1]]);
        expect(remaining.outputName).toBe('实施明细');
        expect(api.post).not.toHaveBeenCalled();
    });

    it('单条切换类型时保留名称和规则，派生类型集合按条目顺序去重', () => {
        render(<Harness initialNode={textNode} />);
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        fireEvent.change(screen.getByLabelText('产物名称 2'), { target: { value: '结构化结果' } });
        fireEvent.change(screen.getByLabelText('产物规则 2'), { target: { value: '包含检查结果' } });
        fireEvent.change(screen.getByLabelText('产物类型 2'), { target: { value: 'JSON' } });
        let saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputs[1]).toMatchObject({ type: 'JSON', name: '结构化结果', instructions: '包含检查结果', jsonSchema: { type: 'object' } });
        expect(saved.outputTypes).toEqual(['FILE', 'JSON']);
        fireEvent.change(screen.getByLabelText('产物类型 1'), { target: { value: 'FILE' } });
        saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputTypes).toEqual(['FILE', 'JSON']);
        expect(saved.outputType).toBe('FILE');
        expect(saved.outputs[0]).toMatchObject({ id: 'stable_text', type: 'FILE', name: '摘要', instructions: '概述关键结论' });
        fireEvent.change(screen.getByLabelText('产物类型 2'), { target: { value: 'FILE' } });
        saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputTypes).toEqual(['FILE']);
        expect(saved.outputs[1].jsonSchema).toBeUndefined();
    });

    it('执行节点仅提供文件和 JSON 对象，新增条目也不能选择字段表单', () => {
        render(<Harness initialNode={textNode} />);
        const firstType = screen.getByLabelText('产物类型 1') as HTMLSelectElement;
        expect([...firstType.options].filter(option => option.value).map(option => option.value)).toEqual(['JSON', 'FILE']);
        expect(within(firstType).queryByRole('option', { name: '字段表单' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        const secondType = screen.getByLabelText('产物类型 2') as HTMLSelectElement;
        expect([...secondType.options].some(option => option.value === 'FORM')).toBe(false);
        fireEvent.change(secondType, { target: { value: 'FORM' } });
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[1].type).toBe('FILE');
    });

    it('未分类的历史表单保留名称规则和字段，添加新产物不能再选择表单', () => {
        const form = { id: 'stable_form', type: 'FORM', name: '历史表单', instructions: '核对必填信息', required: true } as WorkflowOutputDeclaration;
        const schema = { title: '原有字段', fields: [{ key: 'title', label: '标题', type: 'TEXT' as const, required: true }] };
        render(<Harness initialNode={{ ...textNode, nodeCategory: undefined, outputType: 'FORM', outputTypes: ['FORM'], outputs: [form], outputSchema: schema }} formConfiguredSeparately />);
        const formType = screen.getByLabelText('产物类型 1') as HTMLSelectElement;
        expect(formType.value).toBe('FORM');
        expect((within(formType).getByRole('option', { name: '字段表单（历史配置）' }) as HTMLOptionElement).disabled).toBe(true);
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '保留的历史表单' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '补充核对说明' } });
        fireEvent.click(screen.getByRole('button', { name: '添加产物' }));
        const saved = JSON.parse(screen.getByTestId('node').textContent!);
        expect(saved.outputs[0]).toEqual({ ...form, name: '保留的历史表单', instructions: '补充核对说明' });
        expect(saved.outputSchema).toEqual(schema);
        expect(saved.nodeCategory).toBeUndefined();
        expect(within(screen.getByLabelText('产物类型 2')).queryByRole('option', { name: /字段表单/ })).toBeNull();
    });

    it('最后一条不能删除，到达 30 条后禁止继续添加', () => {
        const view = render(<Harness initialNode={textNode} />);
        expect((screen.getByRole('button', { name: '移除产物 摘要' }) as HTMLButtonElement).disabled).toBe(true);
        view.unmount();
        const outputs = Array.from({ length: 30 }, (_, index) => ({ ...textNode.outputs![0], id: `text_${index}`, name: `产物 ${index + 1}` }));
        render(<Harness initialNode={{ ...textNode, outputs }} />);
        expect((screen.getByRole('button', { name: '添加产物' }) as HTMLButtonElement).disabled).toBe(true);
        expect(screen.getAllByRole('article', { name: /^产物 \d+$/ })).toHaveLength(30);
    });

    it('审查节点固定表单，仍能逐条填写名称和规则且不能增加或删除产物', () => {
        render(<Harness initialNode={{ ...textNode, nodeCategory: 'REVIEW', outputType: 'FORM', outputTypes: ['FORM'], outputs: [{ id: 'review_form', type: 'FORM', name: '审查结果', required: true }] }} formConfiguredSeparately />);
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).disabled).toBe(true);
        expect((screen.getByLabelText('产物类型 1') as HTMLSelectElement).value).toBe('FORM');
        expect(screen.queryByRole('button', { name: '添加产物' })).toBeNull();
        expect(screen.queryByRole('button', { name: /移除产物/ })).toBeNull();
        fireEvent.change(screen.getByLabelText('产物名称 1'), { target: { value: '需求审查表' } });
        fireEvent.change(screen.getByLabelText('产物规则 1'), { target: { value: '核对所有必填字段' } });
        expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual([{ id: 'review_form', type: 'FORM', name: '需求审查表', instructions: '核对所有必填字段', required: true }]);
    });
});

describe('统一文件产物配置', () => {
 const fileNode = { id: 'files', type: 'agent', nodeCategory: 'EXECUTION', outputType: 'FILE', outputTypes: ['FILE'], outputs: [{ id: 'prd', type: 'FILE', name: '需求方案', required: true }] } as WorkflowNode;
 it('格式交给规则描述，保留独立命名、规则和必须交付', () => {
  render(<Harness initialNode={fileNode} />);
  expect(screen.queryByLabelText('文件格式 1')).toBeNull();
  fireEvent.change(screen.getByLabelText('产物规则 1'), {target:{value:'输出 Markdown PRD 和 HTML 原型'}});
  fireEvent.click(screen.getByRole('button',{name:'添加产物'}));
  fireEvent.change(screen.getByLabelText('产物名称 2'),{target:{value:'测试方案'}});
  const saved=JSON.parse(screen.getByTestId('node').textContent!);
  expect(saved.outputTypes).toEqual(['FILE']);
  expect(saved.outputs[0]).toMatchObject({id:'prd',required:true,instructions:'输出 Markdown PRD 和 HTML 原型'});
  expect(saved.outputs[1]).toMatchObject({type:'FILE',name:'测试方案',required:false});
 });
 it('高级配置取消不保存，确认保存名称和规则',()=>{
  render(<Harness initialNode={fileNode}/>);
  fireEvent.click(screen.getByRole('button',{name:'配置 文件 产物'}));
  fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物规则'),{target:{value:'输出 PDF'}});
  fireEvent.click(screen.getByRole('button',{name:'取消'}));
  expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual(fileNode.outputs);
  fireEvent.click(screen.getByRole('button',{name:'配置 文件 产物'}));
  fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物规则'),{target:{value:'输出 HTML'}});
  fireEvent.click(screen.getByRole('button',{name:'保存产物配置'}));
  expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[0].instructions).toBe('输出 HTML');
 });
 it('文件示例提供本地文件引用，可校验且不写入业务数据',async()=>{
  api.post.mockResolvedValue({});render(<Harness initialNode={fileNode}/>);
  fireEvent.click(screen.getByText('高级设置'));fireEvent.click(screen.getByRole('button',{name:'校验输出示例'}));
  const results=JSON.parse((screen.getByLabelText('返回结果') as HTMLTextAreaElement).value).results;
  expect(results).toEqual([{outputId:'prd',type:'FILE',materials:[{title:'方案',localFileRef:{relativePath:'docs/plan.扩展名',evidence:{kind:'reply_link'}}}]}]);
  fireEvent.click(screen.getByRole('button',{name:'校验结果'}));
  await waitFor(()=>expect(api.post).toHaveBeenCalledWith('/api/workflows/output-contract:validate',expect.objectContaining({results})));
  expect(JSON.parse(screen.getByTestId('node').textContent!).outputs).toEqual(fileNode.outputs);
 });
 it('无文档跳过默认关闭，保存到节点门禁且不改变重新处理配置',()=>{
  render(<Harness initialNode={fileNode}/>);
  const toggle=screen.getByRole('switch',{name:'无文档时允许跳过'}) as HTMLInputElement;
  expect(toggle.checked).toBe(false);fireEvent.click(toggle);
  expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate.allowEmptyDocuments).toBe(true);
  fireEvent.click(toggle);
  expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate.allowEmptyDocuments).toBe(false);
 });
 it('重新处理默认不影响后续，可单独开启',()=>{
  render(<Harness initialNode={fileNode}/>);
  const toggle=screen.getByRole('switch',{name:'是否影响后续节点'}) as HTMLInputElement;
  expect(toggle.checked).toBe(false);fireEvent.click(toggle);
  expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate.affectDownstream).toBe(true);
 });
 it('多会话位于跳过设置下方，默认关闭且独立保存',()=>{
  render(<Harness initialNode={fileNode}/>);
  const skip=screen.getByRole('switch',{name:'无文档时允许跳过'});
  const multiple=screen.getByLabelText('允许多会话') as HTMLInputElement;
  expect(skip.compareDocumentPosition(multiple) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(multiple.checked).toBe(false);
  fireEvent.click(multiple);
  const node=JSON.parse(screen.getByTestId('node').textContent!);
  expect(node.conversationPolicy.allowMultiple).toBe(true);
  expect(node.stepGate?.allowEmptyDocuments ?? false).toBe(false);
 });
});

it('JSON 产物只编辑规则与 Schema，不提供独立展示配置', () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
    expandOutputAdvanced();
    expect(screen.queryByLabelText('JSON 展示配置')).toBeNull();
    const rules = '在 data.display 中返回通用列表展示描述';
    fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('产物规则'), { target: { value: rules } });
    fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
    expect(JSON.parse(screen.getByTestId('node').textContent!).outputs[1].instructions).toBe(rules);
});

it('节点分类开关与跳过设置同级，保存开关时保留其他节点设置', () => {
    render(<Harness initialNode={{ ...initial, stepGate: { mode: 'USER_CONFIRM', actionLabel: '继续', allowEmptyDocuments: true } }} />);
    const toggle = screen.getByRole('switch', { name: '是否分类' });
    expect((toggle as HTMLInputElement).checked).toBe(false);
    fireEvent.click(toggle);
    expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate).toMatchObject({ classifyDocuments: true, allowEmptyDocuments: true });
    fireEvent.click(toggle);
    expect(JSON.parse(screen.getByTestId('node').textContent!).stepGate.classifyDocuments).toBe(false);
});

import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
const catalog = [
 { value: 'REQUIREMENT', label: '需求', fields: [
 { key: 'title', targetField: 'title', label: '标题', type: 'TEXT', required: true },
 { key: 'priority', targetField: 'priority', label: '优先级', type: 'SINGLE_SELECT', required: true, options: ['P0', 'P1', 'P2', 'P3'] },
 ] },
 { value: 'BUG', label: 'Bug', fields: [{ key: 'severity', targetField: 'severity', label: '严重等级', type: 'SINGLE_SELECT', required: true, options: ['major'] }] },
];
import { WorkflowFieldFormConfig } from './WorkflowFieldFormConfig';
import type { WorkflowNode, WorkflowOutputSchema } from './workflowTypes';

const state = vi.hoisted(() => ({ error: false, pending: false, refetch: vi.fn() }));
vi.mock('./workflowApi', () => ({ useWorkflowFormFieldsQuery: () => ({ data: catalog, isError: state.error, isPending: state.pending, refetch: state.refetch }) }));
const initial: WorkflowOutputSchema = { mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', title: '核对信息', aiSuggestions: false, fields: [{ key: 'title', targetField: 'title', label: '标题', type: 'TEXT', required: true }] };
function Harness({ initialSchema = initial }: { initialSchema?: WorkflowOutputSchema } = {}) {
    const [schema, setSchema] = useState(initialSchema);
    return <><WorkflowFieldFormConfig schema={schema} onChange={(patch) => setSchema({ ...schema, ...patch })} /><output data-testid="schema">{JSON.stringify(schema)}</output></>;
}

describe('字段表单配置与本地预览', () => {
    it('选择已有字段，继承类型和选项，排序、删除并清空跨对象映射', () => {
        render(<Harness />);
        expect(screen.queryByLabelText('表单标题')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'priority' } });
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual(initial);
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        let schema = JSON.parse(screen.getByTestId('schema').textContent!);
        expect(schema.fields[1]).toMatchObject({ key: 'priority', type: 'SINGLE_SELECT', options: ['P0', 'P1', 'P2', 'P3'] });
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect(within(screen.getByLabelText('添加已有字段')).queryByRole('option', { name: '优先级' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '上移 优先级' }));
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        schema = JSON.parse(screen.getByTestId('schema').textContent!);
        expect(schema.fields.map((field: { key: string }) => field.key)).toEqual(['priority', 'title']);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.click(screen.getByRole('button', { name: '删除字段 标题' }));
        fireEvent.change(screen.getByLabelText('修改对象'), { target: { value: 'BUG' } });
        expect(screen.getByRole('button', { name: '切换并清空字段' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '切换并清空字段' }));
        expect(within(screen.getByLabelText('添加已有字段')).getByRole('option', { name: '严重等级' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        schema = JSON.parse(screen.getByTestId('schema').textContent!);
        expect(schema).toMatchObject({ targetType: 'BUG', fields: [], submitMode: 'USER_CONFIRM' });
    });
    it('预填、编辑、建议采纳和模拟提交均不污染配置或请求业务更新', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('预览 标题') as HTMLInputElement).value).toBe('标题预填内容（示例）');
        expect(screen.queryByRole('button', { name: '采纳建议' })).toBeNull();
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        fireEvent.click(screen.getByRole('button', { name: '采纳建议' }));
        expect((screen.getByLabelText('预览 标题') as HTMLInputElement).value).toBe('建议的标题（示例）');
        expect(screen.queryByText('预览提交成功，未修改任何业务数据。')).toBeNull();
        fireEvent.change(screen.getByLabelText('预览 标题'), { target: { value: '' } });
        fireEvent.click(screen.getByRole('button', { name: '模拟确认提交' }));
        expect(screen.getByRole('alert').textContent).toBe('请填写必填字段');
        fireEvent.change(screen.getByLabelText('预览 标题'), { target: { value: '人工修订' } });
        fireEvent.click(screen.getByRole('button', { name: '模拟确认提交' }));
        expect(within(screen.getByRole('region', { name: '字段表单预览' })).getByRole('status').textContent).toBe('预览提交成功，未修改任何业务数据。');
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual(initial);
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual({ ...initial, fields: [{ ...initial.fields[0], aiSuggestions: true }] });
    });
    it('字段目录失败时保留配置并提供重试', () => {
        state.error = true;
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('修改对象') as HTMLSelectElement).disabled).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        expect(state.refetch).toHaveBeenCalled();
        state.error = false;
    });
    it('每个字段独立开启建议，保存、排序和重新打开保留各自设置', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect(screen.queryByRole('switch', { name: 'AI 建议' })).toBeNull();
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'priority' } });
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        expect(screen.getAllByRole('button', { name: '采纳建议' })).toHaveLength(1);
        const priorityPreview = screen.getByLabelText('预览 优先级').closest('.workflow-preview-field') as HTMLElement;
        expect(within(priorityPreview).queryByRole('button', { name: '采纳建议' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '上移 优先级' }));
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!).fields).toMatchObject([
            { key: 'priority', aiSuggestions: false }, { key: 'title', aiSuggestions: true },
        ]);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByRole('switch', { name: 'AI 建议：标题' }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('switch', { name: 'AI 建议：优先级' }) as HTMLInputElement).checked).toBe(false);
    });
    it('旧总开关继承到已有字段，新增字段默认关闭且可单独关闭已有字段', () => {
        render(<Harness initialSchema={{ ...initial, aiSuggestions: true }} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByRole('switch', { name: 'AI 建议：标题' }) as HTMLInputElement).checked).toBe(true);
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'priority' } });
        expect((screen.getByRole('switch', { name: 'AI 建议：优先级' }) as HTMLInputElement).checked).toBe(false);
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        expect(screen.queryByRole('button', { name: '采纳建议' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!).fields).toMatchObject([
            { key: 'title', aiSuggestions: false }, { key: 'priority', aiSuggestions: false },
        ]);
    });
    it('字段明确开关优先于旧总开关，取消后不改变已保存开关', () => {
        const schema = { ...initial, fields: [{ ...initial.fields[0], aiSuggestions: true }] };
        render(<Harness initialSchema={schema} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect(screen.getByRole('button', { name: '采纳建议' })).toBeTruthy();
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual(schema);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByRole('switch', { name: 'AI 建议：标题' }) as HTMLInputElement).checked).toBe(true);
    });
    it('取消丢弃草稿，再次打开读取原配置，保存后摘要更新', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '未保存标题' } });
        fireEvent.click(screen.getByRole('button', { name: '删除字段 标题' }));
        fireEvent.click(screen.getByRole('button', { name: '取消' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual(initial);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单标题') as HTMLInputElement).value).toBe(initial.title);
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '新表单' } });
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'priority' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(screen.getByText('新表单')).toBeTruthy();
        expect(screen.getByText('需求 · 已选 2 个字段')).toBeTruthy();
    });
    it('取消对象切换保留草稿字段，关闭弹窗也不写节点', () => {
        render(<Harness />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('修改对象'), { target: { value: 'BUG' } });
        fireEvent.click(screen.getByRole('button', { name: '取消切换' }));
        expect((screen.getByLabelText('修改对象') as HTMLSelectElement).value).toBe('REQUIREMENT');
        expect(screen.getByRole('button', { name: '删除字段 标题' })).toBeTruthy();
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '草稿标题' } });
        fireEvent.click(screen.getByRole('button', { name: 'close' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual(initial);
    });
});

import { createAbeeWorkflow, createScenarioForm, SCENARIO_CATALOG, SCENARIO_PROFILES, validateScenarioForm } from './workflowScenario';
it('场景表单锁定字段目录，仅允许约定字段展示 AI 建议', () => {
    render(<WorkflowFieldFormConfig schema={SCENARIO_PROFILES.ABEE_BASIC_INFO} onChange={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
    expect((screen.getByLabelText('修改对象') as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: '删除字段 需求名称' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getAllByRole('button', { name: '采纳建议' })).toHaveLength(6);
    expect((screen.getByRole('switch', { name: 'AI 建议：需求描述' }) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole('switch', { name: 'AI 建议：需求描述' }) as HTMLInputElement).checked).toBe(false);
    fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：需求名称' }));
    expect(screen.getAllByRole('button', { name: '采纳建议' })).toHaveLength(5);
    expect(screen.getByText(/动态目录：FUNCTIONAL_MODULES/)).toBeTruthy();
});
it('TS 通知多选与无需通知互斥，采纳仅修改预览草稿', () => {
    const onChange = vi.fn();
    render(<WorkflowFieldFormConfig schema={SCENARIO_PROFILES.ABEE_COLLABORATION} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
    const select = screen.getByLabelText('预览 TS 通知形式') as HTMLSelectElement;
    const choose = (...values: string[]) => {
        for (const option of Array.from(select.options)) option.selected = values.includes(option.value);
        fireEvent.change(select);
    };
    choose('none', 'group_message');
    expect(Array.from(select.selectedOptions).map(option => option.value)).toEqual(['group_message']);
    choose('group_message', 'announcement');
    expect(Array.from(select.selectedOptions).map(option => option.value)).toEqual(['group_message', 'announcement']);
    choose('none', 'group_message', 'announcement');
    expect(Array.from(select.selectedOptions).map(option => option.value)).toEqual(['none']);
    const suggestion = select.closest('.workflow-preview-field')!;
    fireEvent.click(within(suggestion as HTMLElement).getByRole('button', { name: '采纳建议' }));
    expect(Array.from(select.selectedOptions).map(option => option.value)).toEqual(['group_message']);
    expect(onChange).not.toHaveBeenCalled();
    choose();
    fireEvent.click(screen.getByRole('button', { name: '模拟确认提交' }));
    expect(screen.getByRole('alert').textContent).toContain('必填');
});

const integratedNode: WorkflowNode = {
    id: 'form-node', type: 'agent', name: '核对信息', description: '', position: { x: 0, y: 0 },
    outputType: 'FORM', outputTypes: ['FORM', 'MARKDOWN'], outputSchema: initial,
    outputs: [
        { id: 'form_stable_id', type: 'FORM', name: '核对信息结果', required: true, presentation: 'FORM', instructions: '原内容要求' },
        { id: 'notes_stable_id', type: 'MARKDOWN', name: '核对说明', required: false, delivery: 'MATERIALS', presentation: 'DOCUMENT', instructions: '保留文档要求' },
    ],
};

describe('角色协同六项场景表单配置', () => {
    beforeEach(() => Object.assign(state, { error: false, pending: false }));
    afterEach(() => Object.assign(state, { error: false, pending: false }));

    it('普通表单可选择六项场景，取消切换保持字段，取消弹窗不写入节点', () => {
        const onNodeChange = vi.fn();
        render(<IntegratedHarness onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        const type = screen.getByLabelText('表单类型') as HTMLSelectElement;
        expect(type.value).toBe('ENTITY_FIELDS');
        expect(within(type).getByRole('option', { name: '业务字段表单' })).toBeTruthy();
        expect(within(type).getByRole('option', { name: '角色协同确认' })).toBeTruthy();
        expect(within(type).queryByRole('option', { name: /基本信息/ })).toBeNull();
        fireEvent.change(type, { target: { value: 'ABEE_COLLABORATION' } });
        expect(screen.getByRole('button', { name: '切换并替换字段' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '取消切换' }));
        expect(type.value).toBe('ENTITY_FIELDS');
        expect(screen.getByRole('button', { name: '删除字段 标题' })).toBeTruthy();
        fireEvent.change(type, { target: { value: 'ABEE_COLLABORATION' } });
        fireEvent.click(screen.getByRole('button', { name: '切换并替换字段' }));
        expect(type.value).toBe('ABEE_COLLABORATION');
        expect(screen.getByLabelText('预览 TS 通知形式')).toBeTruthy();
        expect(onNodeChange).not.toHaveBeenCalled();
        expect(JSON.parse(screen.getByTestId('integrated-node').textContent!)).toEqual(integratedNode);
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(onNodeChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单类型') as HTMLSelectElement).value).toBe('ENTITY_FIELDS');
        expect(screen.queryByLabelText('预览 TS 通知形式')).toBeNull();
    });

    it('保存完整六项、重排及每字段 AI 设置，保留既有提交动作、产物与能力', () => {
        const originalProfile = JSON.parse(JSON.stringify(SCENARIO_PROFILES.ABEE_COLLABORATION));
        const onNodeChange = vi.fn();
        const node: WorkflowNode = {
            ...integratedNode,
            instruction: '保留节点指令',
            capabilities: { skills: [{ id: 'node-skill', skillId: 'skill-1' }], agents: [] },
            stepGate: { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '保留确认动作' },
        };
        render(<IntegratedHarness node={node} onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单类型'), { target: { value: 'ABEE_COLLABORATION' } });
        fireEvent.click(screen.getByRole('button', { name: '切换并替换字段' }));
        expect((screen.getByLabelText('修改对象') as HTMLSelectElement).disabled).toBe(true);
        expect(screen.queryByLabelText('添加已有字段')).toBeNull();
        for (const field of originalProfile.fields) {
            expect((screen.getByRole('button', { name: `删除字段 ${field.label}` }) as HTMLButtonElement).disabled).toBe(true);
            expect((screen.getByRole('switch', { name: `AI 建议：${field.label}` }) as HTMLInputElement).checked).toBe(true);
        }
        expect((screen.getByLabelText('预览 TS 通知形式') as HTMLSelectElement).multiple).toBe(true);
        expect(within(screen.getByLabelText('预览 GatePay 合约变更')).getByRole('option', { name: 'L2' })).toBeTruthy();
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：是否需要推广' }));
        fireEvent.click(screen.getByRole('button', { name: '上移 TS 通知形式' }));
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange).toHaveBeenCalledTimes(1);
        const saved = JSON.parse(screen.getByTestId('integrated-node').textContent!) as WorkflowNode;
        expect(saved.outputSchema).toMatchObject({ mode: 'SCENARIO_FIELDS', profile: 'ABEE_COLLABORATION', profileVersion: 1, targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM' });
        expect(saved.outputSchema!.fields.map(field => field.key)).toEqual(['tsNotificationForms', 'promotion', 'seoAcceptance', 'riskAcceptance', 'securityAcceptance', 'gatepayContractChange']);
        expect(saved.outputSchema!.fields[0]).toMatchObject({ type: 'MULTI_SELECT', exclusiveOption: 'none', options: ['none', 'group_message', 'announcement', 'help_center_doc', 'special_training'], aiSuggestions: true });
        expect(saved.outputSchema!.fields[1]).toMatchObject({ type: 'SINGLE_SELECT', options: ['yes', 'no'], aiSuggestions: false });
        expect(saved.outputSchema!.fields[5]).toMatchObject({ type: 'SINGLE_SELECT', options: ['not_involved', 'l0', 'l1', 'l2'] });
        expect(validateScenarioForm(saved.outputSchema!)).toBeNull();
        expect(saved.outputs).toEqual(node.outputs);
        expect(saved.stepGate).toEqual(node.stepGate);
        expect(saved.capabilities).toEqual(node.capabilities);
        expect(saved.instruction).toBe(node.instruction);
        expect(SCENARIO_PROFILES.ABEE_COLLABORATION).toEqual(originalProfile);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单类型') as HTMLSelectElement).value).toBe('ABEE_COLLABORATION');
        expect((screen.getByRole('switch', { name: 'AI 建议：是否需要推广' }) as HTMLInputElement).checked).toBe(false);
        expect((screen.getByRole('switch', { name: 'AI 建议：TS 通知形式' }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('button', { name: '上移 TS 通知形式' }) as HTMLButtonElement).disabled).toBe(true);
    });

    it.each(['error', 'pending'] as const)('普通字段目录 %s 不阻止选择及保存六项场景', (catalogState) => {
        state[catalogState] = true;
        const onChange = vi.fn();
        render(<WorkflowFieldFormConfig schema={{ ...initial, fields: [] }} onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单类型') as HTMLSelectElement).disabled).toBe(false);
        fireEvent.change(screen.getByLabelText('表单类型'), { target: { value: 'ABEE_COLLABORATION' } });
        expect(screen.queryByRole('button', { name: '切换并替换字段' })).toBeNull();
        expect(screen.getByLabelText('预览 TS 通知形式')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onChange).toHaveBeenCalledTimes(1);
        expect(onChange.mock.calls[0][0]).toMatchObject({ mode: 'SCENARIO_FIELDS', profile: 'ABEE_COLLABORATION', profileVersion: 1, targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM' });
        expect(onChange.mock.calls[0][0].fields).toHaveLength(6);
        expect(validateScenarioForm(onChange.mock.calls[0][0])).toBeNull();
    });

    it('切回业务字段表单清理场景标记与总 AI 设置，普通字段重新选择', () => {
        render(<Harness initialSchema={SCENARIO_PROFILES.ABEE_COLLABORATION} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单类型'), { target: { value: 'ENTITY_FIELDS' } });
        fireEvent.click(screen.getByRole('button', { name: '切换并替换字段' }));
        expect((screen.getByLabelText('修改对象') as HTMLSelectElement).disabled).toBe(false);
        expect(screen.queryByLabelText('预览 TS 通知形式')).toBeNull();
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'title' } });
        expect((screen.getByRole('switch', { name: 'AI 建议：标题' }) as HTMLInputElement).checked).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        const saved = JSON.parse(screen.getByTestId('schema').textContent!);
        expect(saved).toMatchObject({ mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', fields: [{ key: 'title', targetField: 'title', aiSuggestions: false }] });
        expect(saved.profile).toBeUndefined();
        expect(saved.profileVersion).toBeUndefined();
        expect(saved.aiSuggestions).not.toBe(true);
    });

    it('历史 Abee 基本信息类型保持可见并可保存，不自动替换六项场景', () => {
        const onNodeChange = vi.fn();
        const node = createAbeeWorkflow().nodes[0];
        render(<IntegratedHarness node={node} onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        const type = screen.getByLabelText('表单类型') as HTMLSelectElement;
        expect(type.value).toBe('ABEE_BASIC_INFO');
        expect(within(type).getByRole('option', { name: /基本信息/ })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        const saved = onNodeChange.mock.calls[0][0];
        expect(saved.outputSchema.profile).toBe('ABEE_BASIC_INFO');
        expect(saved.outputSchema.fields.map((field: { key: string }) => field.key)).toEqual(node.outputSchema!.fields.map(field => field.key));
        expect(saved.outputs).toEqual(node.outputs);
        expect(saved.stepGate).toEqual(node.stepGate);
    });
});

function IntegratedHarness({ node: initialNode = integratedNode, onNodeChange, onSchemaChange = vi.fn() }: {
    node?: WorkflowNode;
    onNodeChange: (patch: Partial<WorkflowNode>) => void;
    onSchemaChange?: (patch: Partial<WorkflowOutputSchema>) => void;
}) {
    const [node, setNode] = useState(initialNode);
    return <>
        <WorkflowFieldFormConfig node={node} schema={node.outputSchema!} onChange={onSchemaChange} onNodeChange={(patch) => {
            onNodeChange(patch);
            setNode((current) => ({ ...current, ...patch }));
        }} />
        <output data-testid="integrated-node">{JSON.stringify(node)}</output>
    </>;
}

describe('角色协同场景版本与扩展字段', () => {
    const original = SCENARIO_CATALOG.ABEE_COLLABORATION;
    beforeEach(() => {
        const schema = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        schema.fields.push({ key: 'collaborationNote', label: '补充协作说明', type: 'TEXTAREA', required: false, aiReview: true, aiSuggestions: false });
        SCENARIO_CATALOG.ABEE_COLLABORATION = {
            ...structuredClone(original), latestVersion: 2,
            versions: { ...structuredClone(original.versions), '2': { schema, requiredFieldKeys: [...original.versions['1'].requiredFieldKeys] } },
        };
        Object.assign(state, { error: false, pending: false });
    });
    afterEach(() => {
        SCENARIO_CATALOG.ABEE_COLLABORATION = original;
        Object.assign(state, { error: false, pending: false });
    });

    it('旧六项无版本按 v1 展示，保存与重开不自动升级或回填版本', () => {
        render(<Harness initialSchema={structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION)} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('1');
        expect(screen.queryByLabelText('预览 补充协作说明')).toBeNull();
        expect(within(screen.getByLabelText('添加场景字段')).queryByRole('option', { name: '补充协作说明' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        const saved = JSON.parse(screen.getByTestId('schema').textContent!);
        expect(saved.profileVersion).toBeUndefined();
        expect(saved.fields).toHaveLength(6);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('1');
    });

    it('升级先确认，取消升级保留草稿；确认不自动添加可选字段，取消弹窗不写入节点', () => {
        const legacy = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        legacy.title = '原协作表单';
        render(<Harness initialSchema={legacy} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('场景版本'), { target: { value: '2' } });
        expect(screen.getByRole('button', { name: '升级版本' })).toBeTruthy();
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('1');
        fireEvent.click(screen.getByRole('button', { name: '取消升级' }));
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('1');
        expect(screen.getByRole('switch', { name: 'AI 建议：是否需要推广' })).toBeTruthy();
        fireEvent.change(screen.getByLabelText('场景版本'), { target: { value: '2' } });
        fireEvent.click(screen.getByRole('button', { name: '升级版本' }));
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('2');
        expect((screen.getByLabelText('表单标题') as HTMLInputElement).value).toBe('原协作表单');
        expect(screen.queryByLabelText('预览 补充协作说明')).toBeNull();
        expect(within(screen.getByLabelText('添加场景字段')).getByRole('option', { name: '补充协作说明' })).toBeTruthy();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!)).toEqual(legacy);
    });

    it('确认升级后可添加当前版本可选字段、删除、重加和排序，保存重开保持版本及 AI', () => {
        const legacy = createScenarioForm('ABEE_COLLABORATION', 1);
        legacy.fields[0].aiSuggestions = false;
        const onNodeChange = vi.fn();
        const node = { ...integratedNode, outputSchema: legacy };
        render(<IntegratedHarness node={node} onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('场景版本'), { target: { value: '2' } });
        fireEvent.click(screen.getByRole('button', { name: '升级版本' }));
        const addField = () => fireEvent.change(screen.getByLabelText('添加场景字段'), { target: { value: 'collaborationNote' } });
        addField();
        expect((screen.getByRole('button', { name: '删除字段 是否需要推广' }) as HTMLButtonElement).disabled).toBe(true);
        expect((screen.getByRole('button', { name: '删除字段 补充协作说明' }) as HTMLButtonElement).disabled).toBe(false);
        expect(within(screen.getByLabelText('添加场景字段')).queryByRole('option', { name: '补充协作说明' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '删除字段 补充协作说明' }));
        expect(screen.queryByLabelText('预览 补充协作说明')).toBeNull();
        addField();
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：补充协作说明' }));
        fireEvent.click(screen.getByRole('button', { name: '上移 补充协作说明' }));
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange).toHaveBeenCalledTimes(1);
        const saved = onNodeChange.mock.calls[0][0] as Partial<WorkflowNode>;
        expect(saved.outputSchema).toMatchObject({ mode: 'SCENARIO_FIELDS', profile: 'ABEE_COLLABORATION', profileVersion: 2 });
        expect(saved.outputSchema!.fields).toHaveLength(7);
        expect(saved.outputSchema!.fields[5]).toMatchObject({ key: 'collaborationNote', aiSuggestions: true });
        expect(saved.outputSchema!.fields[0]).toMatchObject({ key: 'promotion', aiSuggestions: false });
        expect(saved.outputs).toEqual(node.outputs);
        expect(validateScenarioForm(saved.outputSchema!)).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('2');
        expect((screen.getByRole('switch', { name: 'AI 建议：补充协作说明' }) as HTMLInputElement).checked).toBe(true);
        expect((screen.getByRole('switch', { name: 'AI 建议：是否需要推广' }) as HTMLInputElement).checked).toBe(false);
    });

    it('新选场景固定 latest 版本，切回业务字段清除 profileVersion', () => {
        render(<Harness initialSchema={{ ...initial, fields: [] }} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单类型'), { target: { value: 'ABEE_COLLABORATION' } });
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('2');
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(JSON.parse(screen.getByTestId('schema').textContent!).profileVersion).toBe(2);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单类型'), { target: { value: 'ENTITY_FIELDS' } });
        fireEvent.click(screen.getByRole('button', { name: '切换并替换字段' }));
        fireEvent.change(screen.getByLabelText('添加已有字段'), { target: { value: 'title' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        const saved = JSON.parse(screen.getByTestId('schema').textContent!);
        expect(saved.profile).toBeUndefined();
        expect(saved.profileVersion).toBeUndefined();
    });

    it.each([99, 0, -1, 1.5])('不可用版本 %s 保留原字段并阻止保存，不回退到业务字段', (version) => {
        const schema = { ...structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION), profileVersion: version };
        const onChange = vi.fn();
        render(<WorkflowFieldFormConfig schema={schema} onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单类型') as HTMLSelectElement).value).toBe('ABEE_COLLABORATION');
        expect(screen.getByLabelText('预览 TS 通知形式')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(screen.getAllByRole('alert').some(alert => /版本不可用/.test(alert.textContent || ''))).toBe(true);
        expect(onChange).not.toHaveBeenCalled();
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('历史基本信息场景的未知版本保留原类型和字段，阻止保存', () => {
        const schema = { ...structuredClone(SCENARIO_PROFILES.ABEE_BASIC_INFO), profileVersion: 99 };
        const onChange = vi.fn();
        render(<WorkflowFieldFormConfig schema={schema} onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        const type = screen.getByLabelText('表单类型') as HTMLSelectElement;
        expect(type.value).toBe('ABEE_BASIC_INFO');
        expect(within(type).getByRole('option', { name: '需求基本信息（场景）' })).toBeTruthy();
        expect(screen.getByLabelText('预览 需求名称')).toBeTruthy();
        expect((screen.getByLabelText('场景版本') as HTMLSelectElement).value).toBe('99');
        expect((screen.getByRole('button', { name: '删除字段 需求名称' }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(screen.getAllByRole('alert').some(alert => /版本不可用/.test(alert.textContent || ''))).toBe(true);
        expect(onChange).not.toHaveBeenCalled();
        expect(screen.getByRole('dialog')).toBeTruthy();
    });
});

describe('字段、提交动作和产物设置统一保存', () => {
    it('高级项默认折叠，保存一次提交完整节点补丁并保留稳定标识及其他文档', () => {
        const onNodeChange = vi.fn();
        const onSchemaChange = vi.fn();
        render(<IntegratedHarness onNodeChange={onNodeChange} onSchemaChange={onSchemaChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        const advanced = screen.getByText('高级设置').closest('details')!;
        expect(advanced.hasAttribute('open')).toBe(false);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('NONE');
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '最终信息表单' } });
        fireEvent.click(screen.getByRole('switch', { name: 'AI 建议：标题' }));
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'CONFIRM_OUTPUTS' } });
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认表单并继续' } });
        fireEvent.click(screen.getByText('高级设置'));
        fireEvent.change(screen.getByLabelText('产物名称'), { target: { value: '最终信息结果' } });
        fireEvent.change(screen.getByLabelText('内容要求'), { target: { value: '保留填写依据' } });
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        expect(onNodeChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange).toHaveBeenCalledTimes(1);
        expect(onSchemaChange).not.toHaveBeenCalled();
        expect(onNodeChange.mock.calls[0][0]).toMatchObject({
            outputSchema: { title: '最终信息表单', fields: [{ key: 'title', targetField: 'title', aiSuggestions: true }] },
            outputs: [
                { ...integratedNode.outputs![0], name: '最终信息结果', instructions: '保留填写依据', required: false },
                integratedNode.outputs![1],
            ],
            stepGate: { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认表单并继续' },
        });
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(screen.getByText('最终信息表单')).toBeTruthy();
        const saved = JSON.parse(screen.getByTestId('integrated-node').textContent!);
        expect(saved.outputs[0].id).toBe('form_stable_id');
        expect(saved.outputs[1]).toEqual(integratedNode.outputs![1]);
    });

    it.each(['取消', 'close'])('%s 后不保存任何字段、动作或产物草稿，再打开恢复原配置', (closeAction) => {
        const onNodeChange = vi.fn();
        render(<IntegratedHarness onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '尚未保存' } });
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'SAVE_BASIC_INFO' } });
        fireEvent.click(screen.getByText('高级设置'));
        fireEvent.change(screen.getByLabelText('产物名称'), { target: { value: '未保存产物' } });
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: closeAction }));
        expect(onNodeChange).not.toHaveBeenCalled();
        expect(JSON.parse(screen.getByTestId('integrated-node').textContent!)).toEqual(integratedNode);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('表单标题') as HTMLInputElement).value).toBe(initial.title);
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('NONE');
        expect((screen.getByLabelText('产物名称') as HTMLInputElement).value).toBe(integratedNode.outputs![0].name);
    });

    it('自定义节点未设置提交动作时，保存字段不自动新增写回动作', () => {
        const onNodeChange = vi.fn();
        render(<IntegratedHarness onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '仅调整表单' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange).toHaveBeenCalledTimes(1);
        expect(onNodeChange.mock.calls[0][0]).toHaveProperty('stepGate', undefined);
        expect(JSON.parse(screen.getByTestId('integrated-node').textContent!).stepGate).toBeUndefined();
    });

    it('产物名称或确认文案无效时阻止整体保存，修正后才提交一次', () => {
        const onNodeChange = vi.fn();
        render(<IntegratedHarness onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.click(screen.getByText('高级设置'));
        fireEvent.change(screen.getByLabelText('产物名称'), { target: { value: '   ' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(screen.getByRole('alert').textContent).toContain('产物名称');
        expect(onNodeChange).not.toHaveBeenCalled();
        expect(screen.getByRole('dialog')).toBeTruthy();
        fireEvent.change(screen.getByLabelText('产物名称'), { target: { value: '修正后的结果' } });
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'CONFIRM_OUTPUTS' } });
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: ' ' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(screen.getByRole('alert').textContent).toContain('文案');
        expect(onNodeChange).not.toHaveBeenCalled();
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: ' 确认信息 ' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange).toHaveBeenCalledTimes(1);
        expect(onNodeChange.mock.calls[0][0].stepGate.actionLabel).toBe('确认信息');
    });

    it('普通节点可以取消已有提交动作，产物与字段配置仍保留', () => {
        const onNodeChange = vi.fn();
        render(<IntegratedHarness node={{ ...integratedNode, stepGate: { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认并继续' } }} onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'NONE' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange.mock.calls[0][0]).toHaveProperty('stepGate', undefined);
        expect(onNodeChange.mock.calls[0][0].outputs).toEqual(integratedNode.outputs);
    });

    it('Abee 模板动作及必须返回可修改，保存保留表单目录和字段 AI 设置', () => {
        const onNodeChange = vi.fn();
        const node = createAbeeWorkflow().nodes[0];
        render(<IntegratedHarness node={node} onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        const action = screen.getByLabelText('提交后动作') as HTMLSelectElement;
        expect(action.disabled).toBe(false);
        expect(action.value).toBe('SAVE_BASIC_INFO');
        expect(within(action).getByRole('option', { name: '不设置提交动作' })).toBeTruthy();
        fireEvent.change(action, { target: { value: 'CONFIRM_OUTPUTS' } });
        fireEvent.click(screen.getByText('高级设置'));
        const required = screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement;
        expect(required.disabled).toBe(false);
        fireEvent.click(required);
        fireEvent.change(screen.getByLabelText('确认按钮文案'), { target: { value: '确认信息' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        const saved = onNodeChange.mock.calls[0][0];
        expect(saved.stepGate).toEqual({ mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '确认信息' });
        expect(saved.outputs).toEqual(node.outputs!.map((output) => output.type === 'FORM' ? { ...output, required: false } : output));
        expect(saved.outputSchema.fields.map((field: { key: string }) => field.key)).toEqual(node.outputSchema!.fields.map((field) => field.key));
        expect(saved.outputSchema.fields.every((field: { aiSuggestions?: boolean; aiReview?: boolean }) => typeof field.aiSuggestions === 'boolean' && (field.aiReview !== false || !field.aiSuggestions))).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('CONFIRM_OUTPUTS');
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'NONE' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange.mock.calls[1][0]).toHaveProperty('stepGate', undefined);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe('NONE');
    });

    it.each(['MISSING', 'CUSTOM'] as const)('Abee 节点动作 %s 时按当前配置保存，不恢复模板动作', (storedAction) => {
        const onNodeChange = vi.fn();
        const node = createAbeeWorkflow().nodes[0];
        node.stepGate = storedAction === 'MISSING' ? undefined : { mode: 'USER_CONFIRM', action: 'CONFIRM_OUTPUTS', actionLabel: '保留原确认文案' };
        render(<IntegratedHarness node={node} onNodeChange={onNodeChange} />);
        expect(onNodeChange).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect(onNodeChange).not.toHaveBeenCalled();
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe(storedAction === 'MISSING' ? 'NONE' : 'CONFIRM_OUTPUTS');
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).disabled).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onNodeChange).toHaveBeenCalledTimes(1);
        expect(onNodeChange.mock.calls[0][0]).toHaveProperty('stepGate', node.stepGate);
    });

    it.each(['取消', 'close'])('Abee 模板修改动作及必须返回后%s，全部草稿丢弃', (closeAction) => {
        const onNodeChange = vi.fn();
        const node = createAbeeWorkflow().nodes[0];
        render(<IntegratedHarness node={node} onNodeChange={onNodeChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        fireEvent.change(screen.getByLabelText('提交后动作'), { target: { value: 'NONE' } });
        fireEvent.click(screen.getByText('高级设置'));
        fireEvent.click(screen.getByRole('switch', { name: '必须返回' }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: closeAction }));
        expect(onNodeChange).not.toHaveBeenCalled();
        expect(JSON.parse(screen.getByTestId('integrated-node').textContent!)).toEqual(node);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect((screen.getByLabelText('提交后动作') as HTMLSelectElement).value).toBe(node.stepGate!.action);
        expect((screen.getByRole('switch', { name: '必须返回' }) as HTMLInputElement).checked).toBe(true);
    });

    it('旧独立调用只保存 schema，不显示节点提交动作或产物高级项', () => {
        const onChange = vi.fn();
        render(<WorkflowFieldFormConfig schema={initial} onChange={onChange} />);
        fireEvent.click(screen.getByRole('button', { name: '配置表单' }));
        expect(screen.queryByLabelText('提交后动作')).toBeNull();
        expect(screen.queryByText('高级设置')).toBeNull();
        fireEvent.change(screen.getByLabelText('表单标题'), { target: { value: '兼容旧调用' } });
        fireEvent.click(screen.getByRole('button', { name: '保存配置' }));
        expect(onChange).toHaveBeenCalledTimes(1);
        expect(onChange.mock.calls[0][0]).toMatchObject({ title: '兼容旧调用', fields: initial.fields });
        expect(onChange.mock.calls[0][0]).not.toHaveProperty('stepGate');
    });
});

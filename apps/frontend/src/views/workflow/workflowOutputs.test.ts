import { describe, expect, it } from 'vitest';
import { changeWorkflowOutputType, getWorkflowOutputs, outputDelivery, outputPresentation, presentationOptions, selectWorkflowOutputs, validateOutputPresentation, validateOutputJSONSchema, validateWorkflowOutputs, workflowOutputExample, workflowOutputsPatch } from './workflowOutputs';
import type { WorkflowNode, WorkflowOutputDeclaration } from './workflowTypes';
const node = { id: 'step', type: 'agent', outputTypes: ['TEXT', 'JSON'] } as WorkflowNode;
describe('产物声明与结果契约', () => {
    it('按条目派生兼容字段，同类型产物的名称和规则独立保留', () => {
        const outputs = [
            { id: 'first', type: 'TEXT' as const, name: '检查结论', instructions: '列出发现的问题', required: true },
            { id: 'second', type: 'TEXT' as const, name: '修改建议', instructions: '逐条给出改进建议', required: false },
            { id: 'report', type: 'MARKDOWN' as const, name: '分析报告', required: true },
        ];
        const patch = workflowOutputsPatch(node, outputs);
        expect(patch).toMatchObject({ outputType: 'TEXT', outputTypes: ['TEXT', 'MARKDOWN'], outputName: '检查结论', outputs });
        expect(validateWorkflowOutputs({ ...node, ...patch })).toBeNull();
        const next = workflowOutputsPatch({ ...node, ...patch }, outputs.slice(1));
        expect(next.outputs?.[0]).toEqual(outputs[1]);
        expect(next.outputTypes).toEqual(['TEXT', 'MARKDOWN']);
        expect(next.outputName).toBe('修改建议');
        expect(workflowOutputsPatch(node, outputs.slice(2)).outputTypes).toEqual(['MARKDOWN']);
    });

    it('单条切换格式保留标识、名称和规则，清除原格式的高级配置', () => {
        const original = { id: 'review', type: 'JSON' as const, name: '评审材料', instructions: '仅包含确认后的材料', required: true, presentation: 'REVIEW_MATERIALS' as const, delivery: 'MATERIALS' as const, reviewConfig: { sources: ['GENERATED' as const], finalSelection: 'USER_SELECT' as const, allowEmptyFinalSelection: false } };
        const changed = changeWorkflowOutputType(original, 'MARKDOWN');
        expect(changed).toEqual({ id: original.id, type: 'MARKDOWN', name: original.name, instructions: original.instructions, required: true, delivery: 'MATERIALS', usage: 'DELIVERABLE' });
        expect(original.reviewConfig.allowEmptyFinalSelection).toBe(false);
        const json = changeWorkflowOutputType(changed, 'JSON');
        expect(json.jsonSchema).toMatchObject({ type: 'object', required: ['summary'] });
        expect(validateWorkflowOutputs({ ...node, ...workflowOutputsPatch(node, [json]) })).toBeNull();
    });

    it('添加表单建立默认字段，保留已有表单并在最后表单删除时清理 Schema', () => {
        const form = { id: 'form', type: 'FORM' as const, name: '检查信息', required: true };
        const added = workflowOutputsPatch(node, [form]);
        expect(added.outputSchema).toMatchObject({ mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', fields: [{ key: 'title' }] });
        const configured = { ...node, ...added, outputSchema: { ...added.outputSchema!, title: '自定义检查项' } };
        expect(workflowOutputsPatch(configured, [form]).outputSchema).toEqual(configured.outputSchema);
        const removed = workflowOutputsPatch(configured, [changeWorkflowOutputType(form, 'TEXT')]);
        expect(removed.outputSchema).toBeUndefined();
    });

    it('旧配置使用确定标识，修改名称及调整类型顺序保留已有配置', () => {
        const outputs = getWorkflowOutputs(node);
        expect(outputs.map((item) => item.id)).toEqual(['text', 'json']);
        outputs[0] = { ...outputs[0], name: '调研报告', instructions: '包含风险' };
        expect(selectWorkflowOutputs({ ...node, outputs }, ['JSON', 'TEXT'])[1]).toEqual(outputs[0]);
        expect(validateWorkflowOutputs({ ...node, outputs })).toBeNull();
    });
    it('新 JSON 类型生成受控结构，未知关键字、空枚举和错误 required 被拦截', () => {
        expect(selectWorkflowOutputs({ ...node, outputTypes: ['TEXT'] }, ['JSON'])[0].jsonSchema).toMatchObject({ required: ['summary'] });
        expect(validateOutputJSONSchema({ type: 'object', properties: { tags: { type: 'array', items: { type: 'string', enum: ['a'] } } } })).toBeNull();
        for (const schema of [{ type: 'object', $ref: 'remote' }, { type: 'object', enum: [] }, { type: 'object', required: ['missing'] }, { type: 'object', properties: null }, { type: 'object', properties: { number: { type: 'integer', enum: ['1'] } } }]) {
            expect(validateOutputJSONSchema(schema)).toBeTruthy();
        }
    });
    it('拒绝重复标识、类型不一致以及缺少 JSON 结构', () => {
        const outputs = getWorkflowOutputs(node);
        expect(validateWorkflowOutputs({ ...node, outputs: outputs.map((item) => ({ ...item, id: 'same' })) })).toBeTruthy();
        expect(validateWorkflowOutputs({ ...node, outputTypes: ['TEXT'], outputs })).toBeTruthy();
        expect(validateWorkflowOutputs({ ...node, outputs: outputs.map((item) => ({ ...item, jsonSchema: undefined })) })).toBeTruthy();
    });
    it('示例逐项带标识，结构化数据与文本使用不同载荷', () => {
        const results = workflowOutputExample(node).results;
        expect(results).toEqual([{ outputId: 'text', type: 'TEXT', content: '产物内容' }, { outputId: 'json', type: 'JSON', data: {} }]);
    });
});

describe('文件和链接产物配置契约', () => {
    const file: WorkflowOutputDeclaration = { id: 'requirements_doc', type: 'FILE', name: '需求说明', instructions: '包含验收条件', required: true, fileConfig: { format: 'DOCX', fileNameRule: '需求说明_{需求编号}.docx' } };
    const link: WorkflowOutputDeclaration = { id: 'prototype_url', type: 'LINK', name: '原型预览', instructions: '覆盖主要交互', required: false, linkConfig: { purpose: '在线原型', addressRule: '提供可访问的 HTTPS 地址' } };
    const configured = (outputs: WorkflowOutputDeclaration[]): WorkflowNode => ({ ...node, nodeCategory: 'EXECUTION', ...workflowOutputsPatch(node, outputs) });

    it('同类型文件和链接逐条序列化，兼容类型列表去重且保留每条独立规则', () => {
        const outputs = [file, { ...file, id: 'requirements_pdf', name: '需求评审版', required: false, fileConfig: { format: 'PDF' as const, fileNameRule: '评审版.pdf' } }, link, { ...link, id: 'repository_url', name: '源码仓库', linkConfig: { purpose: '代码交付', addressRule: '仓库内包含运行说明' } }];
        const serialized = JSON.parse(JSON.stringify(configured(outputs))) as WorkflowNode;
        expect(serialized).toMatchObject({ outputType: 'FILE', outputTypes: ['FILE', 'LINK'], outputName: '需求说明', outputs });
        expect(getWorkflowOutputs(serialized)).toEqual(outputs);
        expect(validateWorkflowOutputs(serialized)).toBeNull();
    });

    it('文件与链接缺省专属配置不增加执行行为，文件格式覆盖常见交付物', () => {
        const outputs = getWorkflowOutputs({ ...node, outputTypes: ['FILE', 'LINK'] });
        expect(outputs[0]).toMatchObject({ id: 'file', type: 'FILE' });
        expect(outputs[1]).toMatchObject({ id: 'link', type: 'LINK' });
        expect(validateWorkflowOutputs(configured(outputs))).toBeNull();
        for (const format of ['ANY', 'PDF', 'DOCX', 'XLSX', 'PPTX', 'CSV', 'IMAGE', 'AUDIO', 'VIDEO', 'ZIP'] as const) {
            expect(validateWorkflowOutputs(configured([{ ...file, fileConfig: { format } }]))).toBeNull();
        }
        for (const output of outputs) {
            expect(presentationOptions(output.type)).toEqual([output.type]);
            expect(outputPresentation(output)).toBe(output.type);
            expect(outputDelivery(output)).toBe(output.type === 'FILE' ? 'MATERIALS' : 'INLINE');
        }
    });

    it('切换文件、链接和其他格式保留名称规则及必交状态，清理不适用的配置', () => {
        const changed = changeWorkflowOutputType(file, 'LINK');
        expect(changed).toEqual({ id: file.id, type: 'LINK', name: file.name, instructions: file.instructions, required: file.required, usage: 'DELIVERABLE', linkConfig: {} });
        const back = changeWorkflowOutputType({ ...changed, linkConfig: link.linkConfig }, 'FILE');
        expect(back).toEqual({ id: file.id, type: 'FILE', name: file.name, instructions: file.instructions, required: file.required, delivery: 'MATERIALS', usage: 'DELIVERABLE', fileConfig: { format: 'ANY' } });
        const json = changeWorkflowOutputType(back, 'JSON');
        expect(json.fileConfig).toBeUndefined();
        expect(json.linkConfig).toBeUndefined();
        expect(json.jsonSchema).toMatchObject({ type: 'object', required: ['summary'] });
        const materials: WorkflowOutputDeclaration = { id: 'document', type: 'MARKDOWN', name: '现有材料', required: true, delivery: 'MATERIALS', presentation: 'DOCUMENT' };
        expect(getWorkflowOutputs(configured([materials]))).toEqual([materials]);
        expect(changeWorkflowOutputType(materials, 'FILE')).toEqual({ id: 'document', type: 'FILE', name: '现有材料', required: true, delivery: 'MATERIALS', usage: 'DELIVERABLE', fileConfig: { format: 'ANY' } });
        expect(file.fileConfig).toEqual({ format: 'DOCX', fileNameRule: '需求说明_{需求编号}.docx' });
    });

    it('拒绝跨类型、非法格式、错误值类型、超长规则及材料交付组合', () => {
        const invalid = [
            { ...file, fileConfig: { format: 'EXE' } },
            { ...file, fileConfig: { format: '' } },
            { ...file, fileConfig: { format: 'PDF', unknown: 'unsupported' } },
            { ...file, fileConfig: { fileNameRule: '字'.repeat(201) } },
            { ...file, fileConfig: { fileNameRule: 123 } },
            { ...file, fileConfig: null },
            { ...file, linkConfig: {} },
            { ...link, linkConfig: { purpose: '字'.repeat(201) } },
            { ...link, linkConfig: { addressRule: '字'.repeat(1001) } },
            { ...link, linkConfig: { purpose: true } },
            { ...link, linkConfig: { purpose: '预览', unknown: 'unsupported' } },
            { ...link, linkConfig: null },
            { ...link, fileConfig: { format: 'ANY' } },
            { id: 'text', type: 'TEXT', name: '说明', required: false, fileConfig: { format: 'ANY' } },
            { ...link, delivery: 'MATERIALS' },
            { ...file, presentation: 'DOCUMENT' },
            { ...link, presentation: 'STRUCTURED' },
            { ...file, jsonSchema: { type: 'object' } },
            { ...link, jsonSchema: { type: 'object' } },
        ];
        for (const output of invalid) {
            expect(validateWorkflowOutputs(configured([output as WorkflowOutputDeclaration])), JSON.stringify(output)).toBeTruthy();
        }
        expect(validateWorkflowOutputs(configured([{ ...file, fileConfig: { format: 'PDF', fileNameRule: '字'.repeat(200) } }, { ...link, linkConfig: { purpose: '字'.repeat(200), addressRule: '字'.repeat(1000) } }]))).toBeNull();
    });

    it('示例以文件引用或链接载荷表达结果，不伪装成内容或材料集合', () => {
        const examples = workflowOutputExample(configured([file, link])).results;
        expect(examples).toEqual([
            { outputId: file.id, type: 'FILE', materials: [{title:'方案',localFileRef:{relativePath:'docs/plan.扩展名',evidence:{kind:'reply_link'}}}] },
            { outputId: link.id, type: 'LINK', url: 'https://example.com/preview' },
        ]);
        expect(examples[0]).toHaveProperty('materials.0.localFileRef.relativePath', expect.stringMatching(/\S/));
        expect(examples[0]).toHaveProperty('materials.0.title', expect.stringMatching(/\S/));
    });
});

describe('Abee 展示与材料契约', () => {
    it('HTML 声明支持同一材料的多个版本，保留独立 outputId', () => {
        const outputs = [{ id: 'prototype', type: 'HTML' as const, name: '交互原型', required: true, delivery: 'MATERIALS' as const, presentation: 'DOCUMENT' as const }];
        const example = workflowOutputExample({ ...node, outputTypes: ['HTML'], outputs });
        expect(example.results[0]).toMatchObject({ outputId: 'prototype', materials: [{ artifactId: 'document', version: 1, type: 'HTML' }, { artifactId: 'document', version: 2, type: 'HTML' }] });
        expect(validateWorkflowOutputs({ ...node, outputTypes: ['HTML'], outputs })).toBeNull();
    });
    it('评审列表包含本轮产物和引用材料，无需作为 JSON 数据展示', () => {
        const outputs = [{ id: 'review', type: 'JSON' as const, name: '评审材料', required: true, delivery: 'MATERIALS' as const, presentation: 'REVIEW_MATERIALS' as const }];
        expect(validateWorkflowOutputs({ ...node, outputTypes: ['JSON'], outputs })).toBeNull();
        expect(workflowOutputExample({ ...node, outputs }).results[0]).toMatchObject({ materials: [{ source: 'CONTEXT' }, { source: 'GENERATED' }] });
        expect(validateWorkflowOutputs({ ...node, outputTypes: ['JSON'], outputs: [{ ...outputs[0], delivery: 'INLINE' }] })).toBeTruthy();
    });
    it('确认规则独立于声明，旧节点无需自动增加门禁', () => {
        expect(validateWorkflowOutputs({ ...node, stepGate: { mode: 'USER_CONFIRM', actionLabel: '' } })).toBeTruthy();
        expect(validateWorkflowOutputs({ ...node, stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认材料并完成' } })).toBeNull();
        expect(getWorkflowOutputs(node)).toEqual(getWorkflowOutputs({ ...node, stepGate: { mode: 'USER_CONFIRM', actionLabel: '继续' } }));
    });
});


describe('新文档默认材料集合，历史配置不迁移', () => {
    it.each(['TEXT', 'MARKDOWN', 'HTML'] as const)('%s 新增和切换格式默认 MATERIALS', (type) => {
        const empty = { ...node, outputs: [] };
        expect(selectWorkflowOutputs(empty, [type])[0].delivery).toBe('MATERIALS');
        const form: WorkflowOutputDeclaration = { id: 'form', type: 'FORM', name: '表单', required: true };
        expect(changeWorkflowOutputType(form, type).delivery).toBe('MATERIALS');
    });
    it.each([undefined, 'INLINE', 'MATERIALS'] as const)('保留历史 delivery=%s，读取和同类型选择不迁移', (delivery) => {
        const output: WorkflowOutputDeclaration = { id: 'doc', type: 'MARKDOWN', name: '文档', required: true, ...(delivery ? { delivery } : {}) };
        const existing = { ...node, outputs: [output] };
        expect(getWorkflowOutputs(existing)).toEqual([output]);
        expect(selectWorkflowOutputs(existing, ['MARKDOWN'])).toEqual([output]);
        expect(changeWorkflowOutputType(output, 'MARKDOWN')).toBe(output);
        expect(outputDelivery(output)).toBe(delivery ?? 'INLINE');
    });
    it('FORM、JSON、LINK 不默认材料集合', () => {
        for (const type of ['FORM', 'JSON', 'LINK'] as const) {
            expect(selectWorkflowOutputs({ ...node, outputs: [] }, [type])[0].delivery).toBeUndefined();
        }
    });
});

 it('新文件产物固定使用 MATERIALS，允许发布', () => {
   const output = selectWorkflowOutputs({ ...node, outputs: [] }, ['FILE'])[0];
   expect(output.delivery).toBe('MATERIALS');
   expect(outputDelivery(output)).toBe('MATERIALS');
   expect(validateOutputPresentation(output)).toBeNull();
 });

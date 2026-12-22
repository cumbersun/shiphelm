import { resolveOutputUsage } from './outputUsage';
import type { WorkflowFileFormat, WorkflowNode, WorkflowOutputDeclaration, WorkflowOutputSchema, WorkflowOutputType, WorkflowOutputPresentation, WorkflowStepGate } from './workflowTypes';

export const OUTPUT_LABELS: Record<WorkflowOutputType, string> = { TEXT: '文本', MARKDOWN: 'Markdown', JSON: 'JSON 对象', HTML: 'HTML', FILE: '文件', LINK: '链接', FORM: '字段表单' };
import { BUSINESS_ACTION_LABELS } from './workflowScenario';

const LEGACY_JSON_SCHEMA = { type: 'object' };
export const DEFAULT_JSON_SCHEMA = { type: 'object', properties: { summary: { type: 'string' } }, required: ['summary'], additionalProperties: false };

export const FILE_FORMAT_LABELS: Record<WorkflowFileFormat, string> = {
    ANY: '不限格式', PDF: 'PDF 文档', DOCX: 'Word（.docx）', XLSX: 'Excel（.xlsx）', PPTX: 'PowerPoint（.pptx）', CSV: 'CSV 表格',
    IMAGE: '图片', AUDIO: '音频', VIDEO: '视频', ZIP: 'ZIP 压缩包',
};


export const PRESENTATION_LABELS: Record<WorkflowOutputPresentation, string> = { DOCUMENT: '文档预览', STRUCTURED: '结构化数据', FILE: '文件引用', LINK: '链接地址', FORM: '字段表单', CONTEXT_LIST: '上下文列表', REVIEW_MATERIALS: '评审材料列表' };
export function outputPresentation(output: WorkflowOutputDeclaration): WorkflowOutputPresentation {
    return output.presentation ?? (output.type === 'JSON' ? 'STRUCTURED' : output.type === 'FORM' ? 'FORM' : output.type === 'FILE' ? 'FILE' : output.type === 'LINK' ? 'LINK' : 'DOCUMENT');
}
export function outputDelivery(output: WorkflowOutputDeclaration) { return output.type === 'FILE' ? 'MATERIALS' : output.delivery ?? 'INLINE'; }
export function presentationOptions(type: WorkflowOutputType): WorkflowOutputPresentation[] {
    return type === 'JSON' ? ['STRUCTURED', 'CONTEXT_LIST', 'REVIEW_MATERIALS'] : type === 'FORM' ? ['FORM'] : type === 'FILE' ? ['FILE'] : type === 'LINK' ? ['LINK'] : ['DOCUMENT'];
}
export function validateOutputPresentation(output: WorkflowOutputDeclaration): string | null {
    const view = outputPresentation(output), delivery = outputDelivery(output);
    if (!presentationOptions(output.type).includes(view) || !['INLINE', 'MATERIALS'].includes(delivery)) return '展示方式与产物格式不匹配';
    if (['FILE', 'CONTEXT_LIST', 'REVIEW_MATERIALS'].includes(view) ? delivery !== 'MATERIALS' : ['STRUCTURED', 'FORM', 'LINK'].includes(view) && delivery !== 'INLINE') return '返回内容与展示方式不匹配';
    if (delivery === 'MATERIALS' && output.jsonSchema !== undefined) return '材料集合使用材料契约，请移除 JSON 结构';
    if (output.contextConfig && (view !== 'CONTEXT_LIST' || !output.contextConfig.categories.length || new Set(output.contextConfig.categories).size !== output.contextConfig.categories.length || output.contextConfig.categories.some(category => !['BUSINESS_RULE', 'HISTORICAL_REQUIREMENT', 'PRODUCT_DOCUMENT'].includes(category)))) return '上下文分类配置无效';
    if (output.reviewConfig && (view !== 'REVIEW_MATERIALS' || output.reviewConfig.finalSelection !== 'USER_SELECT' || !output.reviewConfig.sources.length || new Set(output.reviewConfig.sources).size !== output.reviewConfig.sources.length || output.reviewConfig.sources.some(source => !['GENERATED', 'CONTEXT'].includes(source)))) return '评审材料规则配置无效';
    if (output.fileConfig !== undefined) {
        const config = output.fileConfig;
        if (output.type !== 'FILE' || !config || typeof config !== 'object' || Array.isArray(config)) return '文件配置仅适用于文件产物';
        if (Object.keys(config).some(key => key !== 'format' && key !== 'fileNameRule')) return '文件配置包含不支持的字段';
        if (config.format !== undefined && !Object.prototype.hasOwnProperty.call(FILE_FORMAT_LABELS, config.format)) return '请选择有效的文件格式';
        if (config.fileNameRule !== undefined && (typeof config.fileNameRule !== 'string' || [...config.fileNameRule].length > 200)) return '文件名规则不能超过 200 字';
    }
    if (output.linkConfig !== undefined) {
        const config = output.linkConfig;
        if (output.type !== 'LINK' || !config || typeof config !== 'object' || Array.isArray(config)) return '链接配置仅适用于链接产物';
        if (Object.keys(config).some(key => key !== 'purpose' && key !== 'addressRule')) return '链接配置包含不支持的字段';
        if (config.purpose !== undefined && (typeof config.purpose !== 'string' || [...config.purpose].length > 200)) return '链接用途不能超过 200 字';
        if (config.addressRule !== undefined && (typeof config.addressRule !== 'string' || [...config.addressRule].length > 1000)) return '地址要求不能超过 1000 字';
    }
    if ((output.type === 'FILE' || output.type === 'LINK') && output.jsonSchema !== undefined) return '文件和链接产物不能配置 JSON 结构';
    return null;
}
export function validateWorkflowStepGate(gate?: WorkflowStepGate): string | null {
    if (!gate) return null;
    if (gate.action && !(gate.action in BUSINESS_ACTION_LABELS)) return '业务确认动作无效';
    return gate.mode !== 'USER_CONFIRM' || !gate.actionLabel.trim() || [...gate.actionLabel].length > 80 ? '步骤确认须使用人工确认，并填写不超过 80 字的按钮文案' : null;
}

/** Only for newly configured outputs; legacy declarations keep their existing delivery. */
export function newDocumentDelivery(type: WorkflowOutputType): Partial<WorkflowOutputDeclaration> {
    return { ...(['FILE', 'TEXT', 'MARKDOWN', 'HTML'].includes(type) ? { delivery: 'MATERIALS' as const } : {}), ...(type !== 'FORM' ? { usage: resolveOutputUsage({ type }) } : {}) };
}

export function getWorkflowOutputs(node: WorkflowNode): WorkflowOutputDeclaration[] {
    if (node.outputs) return node.outputs;
    return (node.outputTypes ?? [node.outputType || 'TEXT']).map((type, index) => ({
        id: type.toLowerCase(), type, name: type === 'FORM' ? node.outputSchema?.title || '字段表单' : index === 0 && node.outputName ? node.outputName : OUTPUT_LABELS[type], required: true,
        ...(type === 'JSON' ? { jsonSchema: LEGACY_JSON_SCHEMA } : {}),
    }));
}

export function hasWorkflowFormOutput(node: WorkflowNode): boolean {
    return node.outputType === 'FORM' || Boolean(node.outputTypes?.includes('FORM') || node.outputs?.some((output) => output.type === 'FORM'));
}

export function selectWorkflowOutputs(node: WorkflowNode, types: WorkflowOutputType[]): WorkflowOutputDeclaration[] {
    const previous = getWorkflowOutputs(node);
    return types.flatMap((type) => previous.some(output => output.type === type) ? previous.filter(output => output.type === type) : [{
        id: type.toLowerCase(), type, name: OUTPUT_LABELS[type], required: true, ...newDocumentDelivery(type),
        ...(type === 'JSON' ? { jsonSchema: DEFAULT_JSON_SCHEMA } : {}),
    }]);
}

export function defaultWorkflowFormSchema(): WorkflowOutputSchema {
    return {
        title: '核对基本信息', mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', submitMode: 'USER_CONFIRM', aiSuggestions: false,
        fields: [{ key: 'title', targetField: 'title', label: '标题', type: 'TEXT', required: true }],
    };
}

/** 条目是产物配置真源；旧类型字段仅由当前条目派生，供既有接口读取。 */
export function workflowOutputsPatch(node: WorkflowNode, outputs: WorkflowOutputDeclaration[]): Partial<WorkflowNode> {
    const outputTypes = [...new Set(outputs.map((output) => output.type))];
    return {
        outputs,
        outputTypes,
        outputType: outputs[0]?.type,
        outputName: outputs[0]?.name,
        outputSchema: outputTypes.includes('FORM') ? node.outputSchema ?? defaultWorkflowFormSchema() : undefined,
    };
}

export function changeWorkflowOutputType(output: WorkflowOutputDeclaration, type: WorkflowOutputType): WorkflowOutputDeclaration {
    if (output.type === type) return output;
    const next = { ...output, type };
    delete next.jsonSchema;
    delete next.presentation;
    delete next.delivery;
    Object.assign(next, newDocumentDelivery(type));
    if (type === 'FORM') delete next.usage;
    else if (output.usage) next.usage = output.usage;
    delete next.contextConfig;
    delete next.reviewConfig;
    delete next.fileConfig;
    delete next.linkConfig;
    if (type === 'JSON') next.jsonSchema = structuredClone(DEFAULT_JSON_SCHEMA);
    if (type === 'FILE') next.fileConfig = { format: 'ANY' };
    if (type === 'LINK') next.linkConfig = {};
    return next;
}

export function validateOutputJSONSchema(value: unknown, root = true, depth = 0): string | null {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return 'JSON 结构必须是对象';
    if (root && new TextEncoder().encode(JSON.stringify(value)).length > 65536) return 'JSON 结构不能超过 64 KiB';
    if (depth > 8) return 'JSON 结构嵌套不能超过 8 层';
    const schema = value as Record<string, unknown>;
    const allowed = ['type', 'properties', 'required', 'items', 'enum', 'additionalProperties'];
    if (Object.keys(schema).some((key) => !allowed.includes(key))) return '包含暂不支持的 JSON Schema 关键字';
    if (!['object', 'array', 'string', 'number', 'integer', 'boolean', 'null'].includes(String(schema.type))) return '请选择有效的 JSON 数据类型';
    if (root && schema.type !== 'object') return 'JSON 产物的根类型必须是 object';
    if (schema.type !== 'object' && ['properties', 'required', 'additionalProperties'].some((key) => key in schema)) return '对象属性只能用于 object';
    if (schema.type !== 'array' && 'items' in schema) return 'items 只能用于 array';
    if ('additionalProperties' in schema && typeof schema.additionalProperties !== 'boolean') return 'additionalProperties 必须是布尔值';
    const properties = schema.properties as Record<string, unknown> | undefined;
    if (properties !== undefined && (!properties || typeof properties !== 'object' || Array.isArray(properties) || Object.keys(properties).length > 100)) return 'properties 必须是最多 100 个字段的对象';
    for (const [key, child] of Object.entries(properties ?? {})) {
        if (!key.trim()) return '字段名不能为空';
        const error = validateOutputJSONSchema(child, false, depth + 1);
        if (error) return `${key}：${error}`;
    }
    if ('required' in schema && (!Array.isArray(schema.required) || schema.required.some((key) => typeof key !== 'string' || !Object.prototype.hasOwnProperty.call(properties ?? {}, key)) || new Set(schema.required).size !== schema.required.length)) return 'required 必须引用唯一的已定义字段';
    if (schema.type === 'array') {
        const error = validateOutputJSONSchema(schema.items, false, depth + 1);
        if (error) return `items：${error}`;
    }
    if ('enum' in schema) {
        if (!Array.isArray(schema.enum) || schema.enum.length > 100 || !schema.enum.length) return 'enum 必须是 1–100 个值的数组';
        if (schema.enum.some((item) => !matchesSchemaValue({ ...schema, enum: undefined }, item))) return 'enum 值与字段类型或结构不匹配';
    }
    return null;
}
function matchesSchemaValue(schema: Record<string, unknown>, value: unknown): boolean {
    if (schema.type === 'object') {
        if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
        const object = value as Record<string, unknown>;
        const properties = (schema.properties ?? {}) as Record<string, Record<string, unknown>>;
        if ((schema.required as string[] | undefined)?.some((key) => !Object.prototype.hasOwnProperty.call(object, key))) return false;
        if (Object.entries(object).some(([key, item]) => Object.prototype.hasOwnProperty.call(properties, key) ? !matchesSchemaValue(properties[key], item) : schema.additionalProperties === false)) return false;
    } else if (schema.type === 'array') {
        if (!Array.isArray(value) || value.some((item) => !matchesSchemaValue(schema.items as Record<string, unknown>, item))) return false;
    } else if (schema.type === 'null' ? value !== null : schema.type === 'integer' ? !Number.isInteger(value) : schema.type === 'number' ? typeof value !== 'number' || !Number.isFinite(value) : typeof value !== schema.type) return false;
    return !Array.isArray(schema.enum) || schema.enum.some((item) => JSON.stringify(item) === JSON.stringify(value));
}
export function validateWorkflowOutputs(node: WorkflowNode): string | null {
    const gateError = validateWorkflowStepGate(node.stepGate);
    if (gateError) return gateError;
    if (!node.outputs) return null; // Existing published contracts retain their legacy semantics.
    const types = node.outputTypes ?? [node.outputType || 'TEXT'];
    if (!node.outputs.length || node.outputs.length > 30 || new Set(node.outputs.map(output => output.type)).size !== types.length) return '产物声明必须与选中的类型一致';
    const ids = new Set<string>(); const declaredTypes = new Set<string>();
    for (const output of node.outputs) {
        if ((!/^[a-z][a-z0-9_]{0,63}$/.test(output.id) && !(output.id === 'evidence-images' && output.type === 'FILE')) || ids.has(output.id) || !Object.prototype.hasOwnProperty.call(OUTPUT_LABELS, output.type) || (output.type === 'FORM' && declaredTypes.has(output.type)) || !types.includes(output.type)) return '产物标识或类型无效、重复';
        ids.add(output.id); declaredTypes.add(output.type);
        if (!output.name.trim() || [...output.name].length > 80) return '产物名称不能为空且不能超过 80 字';
        if ([...(output.instructions || '')].length > 4000) return '产物要求不能超过 4000 字';
        const presentationError = validateOutputPresentation(output);
        if (presentationError) return presentationError;
        if (outputDelivery(output) === 'MATERIALS') continue;
        if (output.type === 'JSON') { const error = validateOutputJSONSchema(output.jsonSchema); if (error) return error; }
        else if (output.jsonSchema !== undefined) return '仅 JSON 产物可配置 JSON 结构';
    }
    return null;
}
function schemaExample(raw: unknown): unknown {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
    const schema = raw as Record<string, unknown>;
    if (Array.isArray(schema.enum) && schema.enum.length) return schema.enum[0];
    switch (schema.type) {
        case 'object': return Object.fromEntries(Object.entries((schema.properties ?? {}) as Record<string, unknown>).map(([key, value]) => [key, schemaExample(value)]));
        case 'array': return [schemaExample(schema.items)];
        case 'number': case 'integer': return 1;
        case 'boolean': return true;
        case 'null': return null;
        default: return '示例内容';
    }
}
export function workflowOutputExample(node: WorkflowNode) {
    return { results: getWorkflowOutputs(node).map((output) => ({ outputId: output.id, type: output.type,
        ...(output.type === 'FILE' ? { materials: [{ title: '方案', localFileRef: { relativePath: 'docs/plan.扩展名', evidence: { kind: 'reply_link' } } }] }
            : outputDelivery(output) === 'MATERIALS' ? { materials: materialExamples(output) }
            : output.type === 'LINK' ? { url: 'https://example.com/preview' }
            : output.type === 'JSON' ? { data: schemaExample(output.jsonSchema) }
            : output.type === 'FORM' ? { data: Object.fromEntries((node.outputSchema?.fields ?? []).map((field) => [field.key, (field.type === 'MULTI_SELECT' ? (field.options?.length ? [field.options[0]] : field.optionsSource ? ['example_id'] : []) : field.options?.[0]) ?? (field.type === 'BOOLEAN' ? true : field.type === 'NUMBER' ? 1 : field.type === 'DATE' ? '2026-10-09' : '示例内容')])) }
                : { content: output.type === 'HTML' ? '<!doctype html><html><body><h1>示例产物</h1></body></html>' : output.type === 'MARKDOWN' ? '# 示例产物\n\n产物内容' : '产物内容' }),
    })) };
}

function materialExamples(output: WorkflowOutputDeclaration) {
    const view = outputPresentation(output);
    if (view === 'CONTEXT_LIST' || view === 'REVIEW_MATERIALS') {
        return [{ artifactId: 'context_document', version: 1, name: '业务规则.md', type: 'MARKDOWN', source: 'CONTEXT', category: output.contextConfig?.categories[0] || 'BUSINESS_RULE', reason: '与当前需求相关的业务规则', verificationStatus: 'PENDING', content: '# 业务规则\n\n参考材料' },
            ...(view === 'REVIEW_MATERIALS' ? [{ artifactId: 'prd', version: 1, name: 'PRD.md', type: 'MARKDOWN', source: 'GENERATED', content: '# 需求方案\n\n评审材料' }] : [])];
    }
    const extension = output.type === 'HTML' ? 'html' : output.type === 'MARKDOWN' ? 'md' : 'txt';
    return [1, 2].map((version) => ({ artifactId: 'document', version, name: `document.${extension}`, type: output.type, source: 'GENERATED', content: output.type === 'HTML' ? `<h1>方案 v${version}</h1>` : `方案 v${version}` }));
}

/** Editor-only migration. Published execution snapshots are adapted by the backend. */
export function normalizeFileOutputs(node: WorkflowNode): WorkflowNode {
    if (node.type !== 'agent') return node;
    const outputs = getWorkflowOutputs(node);
    if (!outputs.some(output => ['TEXT', 'MARKDOWN', 'HTML'].includes(output.type) || (output.type === 'FILE' && output.delivery !== 'MATERIALS'))) return node;
    return { ...node, ...workflowOutputsPatch(node, outputs.map(output => ['TEXT', 'MARKDOWN', 'HTML'].includes(output.type) ? changeWorkflowOutputType(output, 'FILE') : output.type === 'FILE' ? { ...output, delivery: 'MATERIALS' } : output)) };
}

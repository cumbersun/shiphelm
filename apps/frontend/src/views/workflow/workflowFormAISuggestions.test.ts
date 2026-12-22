import { describe, expect, it } from 'vitest';
import { workflowFieldAISuggestionsEnabled } from './workflowFormAISuggestions';
import type { WorkflowFormField, WorkflowOutputSchema } from './workflowTypes';

describe('字段 AI 建议开关', () => {
    it.each([
        { global: undefined, field: undefined, expected: false },
        { global: true, field: undefined, expected: true },
        { global: false, field: undefined, expected: false },
        { global: true, field: false, expected: false },
        { global: false, field: true, expected: true },
        { global: undefined, field: true, expected: true },
    ])('字段配置 $field 覆盖旧表单配置 $global，结果为 $expected', ({ global, field, expected }) => {
        const schema: WorkflowOutputSchema = { title: '表单', aiSuggestions: global, fields: [] };
        const definition: WorkflowFormField = { key: 'title', label: '名称', type: 'TEXT', required: true, aiSuggestions: field };
        expect(workflowFieldAISuggestionsEnabled(schema, definition)).toBe(expected);
    });

    it('手动字段不因字段或表单配置开启建议，无表单也保持缺省关闭', () => {
        const field: WorkflowFormField = { key: 'raw', label: '原始信息', type: 'TEXT', required: true, aiReview: false, aiSuggestions: true };
        expect(workflowFieldAISuggestionsEnabled({ title: '表单', fields: [field], aiSuggestions: true }, field)).toBe(false);
        expect(workflowFieldAISuggestionsEnabled({ title: '表单', fields: [field], aiSuggestions: false }, field)).toBe(false);
        expect(workflowFieldAISuggestionsEnabled(undefined, { ...field, aiReview: true, aiSuggestions: undefined })).toBe(false);
    });
});

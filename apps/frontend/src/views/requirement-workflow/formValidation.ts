import { isRichTextBlank } from '@/utils/richTextBlank';
import type { FormValue, RuntimeField } from './runtimeApi';

export function requiredFormErrors(fields: RuntimeField[], values: Record<string, FormValue>) {
    const errors: Record<string, string> = {};
    for (const field of fields) {
        if (!field.required) continue;
        const value = values[field.fieldKey];
        const rich = field.fieldKey === 'description' || field.formType === 'RICH_TEXT';
        const empty = value == null || (Array.isArray(value) ? value.length === 0 : typeof value === 'string' ? rich ? isRichTextBlank(value) : !value.trim() : false);
        if (empty) errors[field.fieldKey] = `${['SINGLE_SELECT', 'MULTI_SELECT', 'BOOLEAN', 'DATE'].includes(field.formType) ? '请选择' : '请输入'}${field.label}`;
    }
    return errors;
}

// Older servers return a labelled FORM_INVALID message rather than field errors.
export function serverFormErrors(fields: RuntimeField[], message: string) {
    const field = fields.find(item => message === `请检查${item.label}的格式或必填值` || message === `缺少字段：${item.label}`);
    return field ? { [field.fieldKey]: message } : undefined;
}

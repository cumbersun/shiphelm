import type { AcceptanceReportContent, AcceptanceTable, EnvironmentAcceptanceContent } from '@/api/acceptanceReportApi';
import { isRichTextBlank } from '@/utils/richTextBlank';

const requiredBasicInfo = {
    acceptor: '请先为任务分配验收人',
    acceptanceEnvironment: '请填写验收环境',
    acceptanceChannel: '请选择验收端',
    deviceModel: '请填写设备型号',
    acceptanceDate: '请选择验收时间',
    testAccount: '请填写测试账号',
};
function hasNonBlankRow(table: AcceptanceTable | undefined): boolean {
    return Boolean(table?.rows.some((row) => Object.values(row.cells).some((cell) => String(cell?.value ?? '').trim() !== '')));
}

export function acceptanceReportErrors(content: AcceptanceReportContent): Record<string, string> {
    const errors: Record<string, string> = {};
    for (const [key, message] of Object.entries(requiredBasicInfo)) {
        if (!content.basicInfo?.[key]?.trim()) errors[key] = message;
    }
    if (!hasNonBlankRow(content.scope?.coreFlow)) errors.coreFlow = '请至少填写一行核心流程';
    for (const group of content.checklist?.groups ?? []) {
        for (const item of group.items) {
            const result = content.checklistResults?.[item.id];
            // 历史数据用 passed=false 且空备注表示不涉及。
            // 显式取消结果后保留备注，但备注不再代表已完成核对。
            if (result?.passed == null && !result?.notApplicable && (result?.notApplicable === false || !result?.remark?.trim())) {
                errors[`checklist-${item.id}`] = '请选择通过或不涉及，或填写未通过原因';
            }
        }
    }
    if (isRichTextBlank(content.resultHtml ?? '')) errors.resultHtml = '请填写验收结果';
    if (!content.conclusion?.trim()) errors.conclusion = '请选择验收结论';
    return errors;
}

export function validatePreReleaseDifference(content: EnvironmentAcceptanceContent): string | null {
    if (content.diffFromTest === undefined) return '请选择与测试环境是否有差异';
    if (content.diffFromTest && isRichTextBlank(content.differenceHtml ?? '')) return '请填写与测试环境的差异说明';
    return null;
}

import {
    BUG_SEVERITY_LABEL,
    BUG_STATUS_LABEL,
    type BugDetail,
} from '@/types/bug';
import type { WorkItem } from '@/types/requirementWorkflow';

export function stripRichText(value?: string | null): string {
    const text = (value ?? '').trim();
    if (!text) return '';
    if (typeof window === 'undefined') return text.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim();
    const div = window.document.createElement('div');
    div.innerHTML = text;
    return (div.textContent || div.innerText || '').replace(/\s+/g, ' ').trim();
}

/** 组装 Bug 修复执行提示词，供 Bug 执行页与 Bug 详情「本地工具」按钮共用。 */
export function buildBugExecutionPrompt(bug: BugDetail, workItem: WorkItem | undefined, userPrompt: string): string {
    const fields = [
        `Bug：${bug.bugNo ? `${bug.bugNo} ` : ''}${bug.title}`,
        `当前状态：${BUG_STATUS_LABEL[bug.status] ?? bug.status}`,
        `严重程度：${BUG_SEVERITY_LABEL[bug.severity] ?? bug.severity}`,
        bug.bugType ? `缺陷类型：${bug.bugType}` : '',
        bug.clientType ? `缺陷所属端：${bug.clientType}` : '',
        bug.assignees?.length ? `处理人：${bug.assignees.map(a => a.userName).join('、')}` : '',
        workItem?.title ? `执行事项：${workItem.title}` : '',
        bug.expectedResult ? `预期结果：${stripRichText(bug.expectedResult)}` : '',
        bug.actualResult ? `实际结果：${stripRichText(bug.actualResult)}` : '',
        bug.description ? `缺陷描述：${stripRichText(bug.description)}` : '',
    ].filter(Boolean);

    const lines = [
        '你正在处理一个 Bug 修复任务。',
        '',
        '任务信息：',
        ...fields.map((line) => `- ${line}`),
        '',
        '执行要求：',
        '- 阅读相关代码，定位缺陷原因。',
        '- 做最小必要修改，避免无关重构。',
        '- 完成后运行必要验证，并说明修改点、验证结果和风险。',
    ];

    if (userPrompt.trim()) {
        lines.push('', '补充说明：', userPrompt.trim());
    }

    return lines.join('\n');
}

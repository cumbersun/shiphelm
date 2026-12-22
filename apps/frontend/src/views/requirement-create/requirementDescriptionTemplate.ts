/**
 * 新建需求时预填进描述编辑器的模板。
 *
 * 目的是把「为什么做、解决什么问题、初步思路」这三件事框住，详细的产品流程和交互
 * 留到「方案设计」环节，所以这里只留标题和空条目，不给示例文字。
 */
export const REQUIREMENT_DESCRIPTION_TEMPLATE = [
    '<p><strong>背景</strong></p>',
    '<ul><li>原始需求：</li><li>要解决的问题：</li></ul>',
    '<p><strong>初步方案</strong></p>',
    '<ul><li>计划怎么解决：（1～2 句话）</li></ul>',
].join('');

/** 模板本身不算用户填的内容，比较落到纯文本上——编辑器回写的 HTML 会带自己的属性和空白 */
export function isRequirementDescriptionTemplate(html: string): boolean {
    const toPlainText = (value: string) => value
        .replace(/<[^>]*>/g, '\n')
        .replace(/&nbsp;/g, ' ')
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean)
        .join('\n');
    const text = toPlainText(html);
    if (!text) return false;
    return text === toPlainText(REQUIREMENT_DESCRIPTION_TEMPLATE);
}

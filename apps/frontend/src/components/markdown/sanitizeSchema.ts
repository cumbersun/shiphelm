import { defaultSchema } from 'rehype-sanitize';
import type { Options as SanitizeSchema } from 'rehype-sanitize';

/**
 * Markdown 正文里的原始 HTML 净化 schema。
 *
 * 以 rehype-sanitize 自带的 GitHub schema 为底，只做三处必要放行：
 * 1. `td`/`th` 的 colSpan/rowSpan —— 产品方案类文档用原始 HTML 表格做单元格合并，
 *    GFM 管道表格语法表达不了，GitHub schema 默认会把这两个属性剥掉。
 * 2. `img` 的 `data:` 协议 —— 归档产物里存在内联 base64 图片。
 * 3. `a` 的 `tel:` 协议。
 *
 * 刻意**不**放行 `style`：内联样式会和 Tailwind 主题变量打架，且是额外攻击面。
 *
 * hast 的属性名是驼峰（rowSpan / colSpan），但原始 HTML 里作者写的是小写，
 * 两种都列上以防不同 parser 版本行为差异。
 */
const SPAN_ATTRS = ['colSpan', 'rowSpan', 'colspan', 'rowspan'];

export const markdownSanitizeSchema: SanitizeSchema = {
    ...defaultSchema,
    protocols: {
        ...defaultSchema.protocols,
        href: [...(defaultSchema.protocols?.href ?? []), 'tel'],
        src: [...(defaultSchema.protocols?.src ?? []), 'data'],
    },
    attributes: {
        ...defaultSchema.attributes,
        td: [...(defaultSchema.attributes?.td ?? []), ...SPAN_ATTRS],
        th: [...(defaultSchema.attributes?.th ?? []), ...SPAN_ATTRS],
    },
};

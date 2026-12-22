import { markdownToEditorHtml } from '@/components/richTextMarkdownPaste';

/** Stored HTML stays intact; Markdown/plain text uses the shared editor parser. */
export function descriptionHtml(value: string) {
    return /<\/?(?:p|div|span|h[1-6]|ul|ol|li|br|strong|em|b|i|a|img|table|blockquote|pre|code)\b[^>]*>/i.test(value)
        ? value : markdownToEditorHtml(value);
}

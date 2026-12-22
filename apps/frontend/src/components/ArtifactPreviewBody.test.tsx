import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import { ArtifactPreviewBody } from './ArtifactPreviewBody';

test('renders extracted DOCX content as Markdown and marks the matching block', () => {
    const body = '# 页面范围\n\n| 列表页 | 分期 |\n| --- | --- |\n| 项目 / Bug 列表 | P1 |';
    const quote = '| 项目 / Bug 列表 | P1 |';
    const start = body.indexOf(quote);
    const markup = renderToStaticMarkup(
        <ArtifactPreviewBody
            fileName="快捷搜索.docx"
            body={body}
            scrollClassName="preview"
            plainPreClassName="plain"
            previewSource="task-result"
            format="markdown"
            mimeType="text/markdown"
            highlightRange={{ start, end: start + quote.length }}
            highlightFallbackText={quote}
        />,
    );

    assert.match(markup, /<h1/);
    assert.match(markup, /<table/);
    assert.match(markup, /data-artifact-preview-highlight="active"/);
    assert.doesNotMatch(markup, /# 页面范围/);
});

test('keeps Markdown preview and shows a location hint when the source range cannot be mapped', () => {
    const markup = renderToStaticMarkup(
        <ArtifactPreviewBody
            fileName="快捷搜索.md"
            body="# 页面范围\n\n当前正文已发生变化。"
            scrollClassName="preview"
            plainPreClassName="plain"
            previewSource="task-result"
            format="markdown"
            mimeType="text/markdown"
            highlightRequested
            highlightFallbackText="历史定位原文"
        />,
    );

    assert.match(markup, /<h1/);
    assert.match(markup, /定位内容：/);
    assert.match(markup, /历史定位原文/);
});

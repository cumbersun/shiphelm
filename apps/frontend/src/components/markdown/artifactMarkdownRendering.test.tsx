import { describe, expect, test } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';

function renderMarkdown(body: string, extra?: { highlightRange?: { start: number; end: number } }) {
    return renderToStaticMarkup(
        <ArtifactPreviewBody
            fileName="产品方案.md"
            body={body}
            scrollClassName="preview"
            plainPreClassName="plain"
            previewSource="task-result"
            format="markdown"
            mimeType="text/markdown"
            highlightRange={extra?.highlightRange}
        />,
    );
}

describe('原始 HTML 与表格合并', () => {
    const htmlTable = [
        '# 任务管理',
        '',
        '<table>',
        '  <thead>',
        '    <tr><th>流程节点</th><th>任务</th></tr>',
        '  </thead>',
        '  <tbody>',
        '    <tr>',
        '      <td rowspan="2"><strong>需求设计</strong></td>',
        '      <td>产品方案设计</td>',
        '    </tr>',
        '    <tr><td colspan="2">开发联调</td></tr>',
        '  </tbody>',
        '</table>',
    ].join('\n');

    test('原始 HTML 表格被渲染出来，而不是被丢弃', () => {
        const markup = renderMarkdown(htmlTable);
        expect(markup).toMatch(/<table/);
        expect(markup).toMatch(/流程节点/);
        expect(markup).toMatch(/产品方案设计/);
    });

    test('rowspan / colspan 透传到 DOM，合并单元格生效', () => {
        const markup = renderMarkdown(htmlTable);
        expect(markup).toMatch(/rowspan="2"/i);
        expect(markup).toMatch(/colspan="2"/i);
    });

    test('表格内的行内 HTML 标签保留', () => {
        expect(renderMarkdown(htmlTable)).toMatch(/<strong[^>]*>需求设计<\/strong>/);
    });

    test('script 等危险标签被净化掉', () => {
        const markup = renderMarkdown('正文\n\n<script>alert(1)</script>\n\n<img src="x" onerror="alert(1)">');
        expect(markup).not.toMatch(/<script/i);
        expect(markup).not.toMatch(/onerror/i);
    });

    test('内联 style 不被放行，避免和主题变量打架', () => {
        expect(renderMarkdown('<p style="color:red">红字</p>')).not.toMatch(/style="color:red"/);
    });
});

describe('既有能力不回归', () => {
    test('GFM 管道表格照常渲染', () => {
        const markup = renderMarkdown('| 列表页 | 分期 |\n| --- | --- |\n| 项目 / Bug 列表 | P1 |');
        expect(markup).toMatch(/<table/);
        expect(markup).toMatch(/项目 \/ Bug 列表/);
    });

    test('rehype-raw 之后基于 offset 的高亮定位仍然命中', () => {
        const body = '# 页面范围\n\n| 列表页 | 分期 |\n| --- | --- |\n| 项目 / Bug 列表 | P1 |';
        const quote = '| 项目 / Bug 列表 | P1 |';
        const start = body.indexOf(quote);
        const markup = renderMarkdown(body, { highlightRange: { start, end: start + quote.length } });
        expect(markup).toMatch(/data-artifact-preview-highlight="active"/);
    });

    test('原始 HTML 块内的节点也能被高亮定位命中', () => {
        const body = '# 标题\n\n<table><tbody><tr><td>命中我</td></tr></tbody></table>';
        const start = body.indexOf('<table>');
        const markup = renderMarkdown(body, { highlightRange: { start, end: body.length } });
        expect(markup).toMatch(/data-artifact-preview-highlight="active"/);
    });
});

describe('代码块分发', () => {
    test('mermaid 围栏交给 MermaidBlock，而不是当普通代码块', () => {
        const markup = renderMarkdown('```mermaid\nflowchart TD\n  A-->B\n```');
        expect(markup).toMatch(/mermaid/);
        expect(markup).toMatch(/流程图渲染中/);
    });

    test('带语言的代码块走 shiki 高亮容器并带语言标签', () => {
        const markup = renderMarkdown('```ts\nconst a = 1;\n```');
        expect(markup).toMatch(/typescript/);
        expect(markup).toMatch(/const a = 1;/);
    });

    test('svg 围栏走沙箱 iframe', () => {
        const markup = renderMarkdown('```svg\n<svg><circle r="4"/></svg>\n```');
        expect(markup).toMatch(/<iframe/);
        expect(markup).toMatch(/SVG 预览/);
    });

    test('无语言围栏保持原来的 pre 渲染', () => {
        const markup = renderMarkdown('```\n纯文本块\n```');
        expect(markup).toMatch(/<pre/);
        expect(markup).toMatch(/纯文本块/);
    });
});

describe('补齐的基础元素', () => {
    test('h4 / h5 / h6 有各自的样式映射', () => {
        const markup = renderMarkdown('#### 四级\n\n##### 五级\n\n###### 六级');
        expect(markup).toMatch(/<h4[^>]*class=/);
        expect(markup).toMatch(/<h5[^>]*class=/);
        expect(markup).toMatch(/<h6[^>]*class=/);
    });

    test('删除线渲染成 del', () => {
        expect(renderMarkdown('~~废弃~~')).toMatch(/<del[^>]*>废弃<\/del>/);
    });

    test('任务列表复选框只读', () => {
        const markup = renderMarkdown('- [x] 已完成\n- [ ] 待办');
        expect(markup).toMatch(/type="checkbox"/);
        expect(markup).toMatch(/disabled/);
    });
});

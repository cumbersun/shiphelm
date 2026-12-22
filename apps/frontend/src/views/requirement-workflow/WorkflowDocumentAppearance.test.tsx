import { afterEach, expect, test } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import { documentTitle, WorkflowDocumentIcon } from './WorkflowDocumentAppearance';
import { classifiesDocuments } from '../workflow/documentClassification';
afterEach(cleanup);
test('file suffix follows the real file; links and existing suffixes stay unchanged', () => {
    expect(documentTitle('报告', { fileName: 'reports/result.pdf' })).toBe('报告.pdf');
    expect(documentTitle('报告.MD', { format: 'MARKDOWN' })).toBe('报告.MD');
    expect(documentTitle('链接', { kind: 'LINK', fileName: 'page.html' })).toBe('链接');
    expect(documentTitle('未知文件', { format: 'FILE' })).toBe('未知文件');
});
test.each([
    [{ format: 'MARKDOWN' }, 'file'], [{ fileName: 'report.pdf' }, 'file'],
    [{ format: 'HTML' }, 'html'], [{ fileName: 'page.HTM' }, 'html'],
    [{ kind: 'LINK', fileName: 'page.html' }, 'link'],
])('uses fixed file, HTML and link icons (%j)', (document, kind) => {
    const { container } = render(<WorkflowDocumentIcon document={document} />);
    expect(container.querySelector('[data-document-icon]')?.getAttribute('data-document-icon')).toBe(kind);
});
test('legacy context nodes classify, ordinary nodes do not, explicit false wins', () => {
    expect(classifiesDocuments({ outputs: [{ name: '上下文', presentation: 'CONTEXT_LIST' }] })).toBe(true);
    expect(classifiesDocuments({ outputs: [{ name: '业务规则' }] })).toBe(true);
    expect(classifiesDocuments({ outputs: [{ name: '方案' }] })).toBe(false);
    expect(classifiesDocuments({ stepGate: { classifyDocuments: false }, outputs: [{ name: '业务规则' }] })).toBe(false);
});

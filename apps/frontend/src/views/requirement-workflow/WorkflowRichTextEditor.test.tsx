import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, render, waitFor } from '@testing-library/react';
import { createRef } from 'react';
import { WorkflowRichTextEditor, type WorkflowRichTextHandle } from './WorkflowRichTextEditor';
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
test('real requirement editor retains Markdown document structure and does not mark initial load dirty', async () => {
    Range.prototype.getBoundingClientRect = () => new DOMRect();
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    const ref = createRef<WorkflowRichTextHandle>();
    const change = vi.fn();
    const markdown = '# Title\n\n1. first\n2. second\n\n> quote\n\n[link](https://example.com)\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n```js\nconst a = 1;\n```';
    const view = render(<WorkflowRichTextEditor ref={ref} value={markdown} disabled={false} onChange={change} />);
    await view.findByRole('toolbar');
    await waitFor(async () => {
        const output = await ref.current!.getDocument();
        expect(output).toContain('# Title');
        expect(output).toMatch(/1\.\s+first/);
        expect(output).toContain('quote');
        expect(output).toContain('[link](https://example.com)');
        expect(output).toContain('const a = 1;');
        expect(output).toContain('| A | B |');
    });
    expect(change).not.toHaveBeenCalled();
});

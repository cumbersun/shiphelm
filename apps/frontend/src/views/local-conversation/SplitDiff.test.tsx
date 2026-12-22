import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, render, screen, within } from '@testing-library/react';
import { SplitDiff, splitPatch } from './SplitDiff';

vi.mock('shiki', () => ({ codeToTokens: async (code: string) => ({ tokens: code.split('\n').map((content) => [{ content, color: 'blue' }]) }) }));
afterEach(cleanup);

test('hunks discard metadata, align replacements and preserve revision line numbers', () => {
    const rows = splitPatch('diff --git a/a b/a\nindex abc..def\n--- a/a\n+++ b/a\n@@ -55,3 +55,4 @@\n context\n-old\n+new\n+extra\n tail\n@@ -70 +71 @@\n-last\n+final\n\\ No newline at end of file');
    expect(rows[0]).toEqual({ omitted: 54 });
    expect(rows[2]).toEqual({ left: { number: 56, text: 'old', changed: true }, right: { number: 56, text: 'new', changed: true } });
    expect(rows[3]).toEqual({ left: undefined, right: { number: 57, text: 'extra', changed: true } });
    expect(rows[4].left?.number).toBe(57); expect(rows[4].right?.number).toBe(58);
    expect(rows[5]).toEqual({ omitted: 12 });
    expect(rows[6].left?.number).toBe(70); expect(rows[6].right?.number).toBe(71);
});

test('new, deleted, untracked and metadata-only files have honest sides', () => {
    expect(splitPatch('@@ -0,0 +1,2 @@\n+one\n+two').map((row) => [row.left, row.right?.number])).toEqual([[undefined, 1], [undefined, 2]]);
    expect(splitPatch('@@ -1,1 +0,0 @@\n-old')[0].right).toBeUndefined();
    expect(splitPatch('+  indented\n+', true)[1].right).toEqual({ number: 2, text: '', changed: true });
    expect(splitPatch('old mode 100644\nnew mode 100755')).toEqual([]);
});

test('split view renders highlighted source, gutters and padding without executing HTML', async () => {
    const { container } = render(<SplitDiff path="a.html" patch={'@@ -1 +1,2 @@\n-old\n+<script>alert(1)</script>\n+extra'} />);
    const old = screen.getByRole('region', { name: '旧代码' });
    const next = screen.getByRole('region', { name: '新代码' });
    expect(within(old).getByText('old')).toBeTruthy();
    expect(within(next).getByText('<script>alert(1)</script>')).toBeTruthy();
    expect(old.querySelectorAll('.missing')).toHaveLength(1);
    expect(next.querySelectorAll('.cli-diff-number')[1].textContent).toBe('2');
    expect(container.querySelector('script')).toBeNull();
    expect(container.textContent).not.toContain('@@');
});

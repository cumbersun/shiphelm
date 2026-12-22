import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ResizableFileTree, treeWidthLimits } from './ResizableFileTree';
import { FileTypeIcon, fileIconKind } from './FileTypeIcon';

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

test('limits use three times responsive default and preserve source space', () => {
    expect(treeWidthLimits(1600, 1000)).toEqual({ base: 210, min: 120, max: 630 });
    expect(treeWidthLimits(1000, 900).max).toBe(450);
    expect(treeWidthLimits(600, 600).max).toBe(360);
    expect(treeWidthLimits(600, 200).max).toBe(100);
});

test('keyboard resize is bounded, survives collapse and can reset', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 1200, height: 800, left: 0, right: 1200, top: 0, bottom: 800, x: 0, y: 0, toJSON() {} });
    const { rerender } = render(<ResizableFileTree open><span>文件树</span></ResizableFileTree>);
    const handle = screen.getByRole('separator', { name: '调整文件目录宽度' });
    const max = handle.getAttribute('aria-valuemax');
    fireEvent.keyDown(handle, { key: 'End' });
    expect(handle.getAttribute('aria-valuenow')).toBe(max);
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    expect(handle.getAttribute('aria-valuenow')).toBe(max);
    rerender(<ResizableFileTree open={false}><span>文件树</span></ResizableFileTree>);
    expect(screen.queryByRole('separator')).toBeNull();
    rerender(<ResizableFileTree open><span>文件树</span></ResizableFileTree>);
    expect(handle.getAttribute('aria-valuenow')).toBe(max);
    fireEvent.doubleClick(handle);
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(Number(max) / 3);
});

test('file names map to inline SVG without image assets', () => {
    const cases = { 'a.go': 'go', 'a.tsx': 'react', 'a.ts': 'ts', 'a.js': 'js', 'a.html': 'html', 'package.json': 'json', 'README.md': 'markdown', Dockerfile: 'docker', '.dockerignore': 'docker', '.gitignore': 'git', '.gitlab-ci.yml': 'yaml', 'pnpm-lock.yaml': 'yaml', 'install.sh': 'shell', '.env': 'file' };
    for (const [name, kind] of Object.entries(cases)) expect(fileIconKind(name)).toBe(kind);
    const { container } = render(<><FileTypeIcon path="a.tsx" /><FileTypeIcon folder stacked /></>);
    expect(container.querySelectorAll('svg')).toHaveLength(2);
    expect(container.querySelector('img,image')).toBeNull();
});

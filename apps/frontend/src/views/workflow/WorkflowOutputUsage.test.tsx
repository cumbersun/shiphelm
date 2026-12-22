import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { WorkflowOutputsConfig } from './WorkflowOutputsConfig';
import type { WorkflowNode } from './workflowTypes';
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
test('output usage is configured per declaration and preserves sibling outputs', () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    const onChange = vi.fn();
    const node: WorkflowNode = { id: 'n', name: '任意节点', description: '', type: 'agent', nodeCategory: 'EXECUTION', position: { x: 0, y: 0 }, outputs: [{ id: 'references', name: '参考资料', type: 'FILE', required: false }, { id: 'prd', name: 'PRD', type: 'FILE', required: true }] };
    render(<WorkflowOutputsConfig node={node} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: '配置 文件 产物 参考资料' }));
    fireEvent.change(screen.getByLabelText('产物用途'), { target: { value: 'REFERENCE' } });
    fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ outputs: [expect.objectContaining({ id: 'references', usage: 'REFERENCE' }), expect.objectContaining({ id: 'prd', required: true })] }));
});


test.each(['REFERENCE', 'DELIVERABLE'] as const)('JSON supports explicit %s usage independently of presentation', usage => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    const onChange = vi.fn();
    const node: WorkflowNode = { id: 'n', name: '节点', description: '', type: 'agent', nodeCategory: 'EXECUTION', position: { x: 0, y: 0 }, outputs: [{ id: 'json', name: '结构化结果', type: 'JSON', required: false, presentation: 'STRUCTURED', jsonSchema: { type: 'object', properties: { title: { type: 'string' } } } }] };
    render(<WorkflowOutputsConfig node={node} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: '配置 JSON 对象 产物' }));
    expect((screen.getByLabelText('产物用途') as HTMLSelectElement).value).toBe('REFERENCE');
    expect(screen.getByLabelText('展示方式')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('产物用途'), { target: { value: usage } });
    fireEvent.click(screen.getByRole('button', { name: '保存产物配置' }));
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ outputs: [expect.objectContaining({ id: 'json', type: 'JSON', usage, presentation: 'STRUCTURED' })] }));
});

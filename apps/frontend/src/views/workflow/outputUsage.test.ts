import { expect, test } from 'vitest';
import { resolveOutputUsage } from './outputUsage';
import { changeWorkflowOutputType, newDocumentDelivery } from './workflowOutputs';

const types = ['FILE', 'TEXT', 'MARKDOWN', 'HTML', 'LINK', 'JSON'] as const;
test.each(types)('%s honors explicit usage regardless of its default', type => {
    expect(resolveOutputUsage({ type, usage: 'REFERENCE' })).toBe('REFERENCE');
    expect(resolveOutputUsage({ type, usage: 'DELIVERABLE' })).toBe('DELIVERABLE');
    const expected = type === 'JSON' ? 'REFERENCE' : 'DELIVERABLE';
    expect(resolveOutputUsage({ type })).toBe(expected);
    expect(newDocumentDelivery(type).usage).toBe(expected);
    for (const usage of ['REFERENCE', 'DELIVERABLE'] as const) {
        expect(changeWorkflowOutputType({ id: 'out', type, usage, name: '产物', required: true }, type === 'JSON' ? 'FILE' : 'JSON').usage).toBe(usage);
    }
});

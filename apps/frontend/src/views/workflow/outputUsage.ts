export type OutputUsage = 'REFERENCE' | 'DELIVERABLE';

// Explicit configuration always wins. Defaults only support older declarations.
export function resolveOutputUsage(output: { type: string; usage?: OutputUsage }): OutputUsage {
    if (output.usage) return output.usage;
    return ['FILE', 'TEXT', 'MARKDOWN', 'HTML', 'LINK'].includes(output.type) ? 'DELIVERABLE' : 'REFERENCE';
}

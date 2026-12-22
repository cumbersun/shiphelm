import { describe, expect, it } from 'vitest';
import { tokenizeCode } from './activityCodeHighlight';

describe('activityCodeHighlight', () => {
    it('tokenizes keywords, strings, comments, numbers, booleans, and functions', () => {
        const code = `import { useState } from 'react';
// Test comment
function run(val) {
    const num = 123.45;
    if (val === true) {
        return "result";
    }
    return null;
}`;
        const tokens = tokenizeCode(code);

        expect(tokens.some((t) => t.type === 'keyword' && code.slice(t.from, t.to) === 'import')).toBe(true);
        expect(tokens.some((t) => t.type === 'string' && code.slice(t.from, t.to) === "'react'")).toBe(true);
        expect(tokens.some((t) => t.type === 'comment' && code.slice(t.from, t.to) === '// Test comment')).toBe(true);
        expect(tokens.some((t) => t.type === 'function' && code.slice(t.from, t.to) === 'run')).toBe(true);
        expect(tokens.some((t) => t.type === 'number' && code.slice(t.from, t.to) === '123.45')).toBe(true);
        expect(tokens.some((t) => t.type === 'boolean' && code.slice(t.from, t.to) === 'true')).toBe(true);
        expect(tokens.some((t) => t.type === 'boolean' && code.slice(t.from, t.to) === 'null')).toBe(true);
    });
});

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../../../index.css', import.meta.url), 'utf8');

test('Skill.md document text uses the full detail pane width', () => {
    assert.match(
        css,
        /\.agent-markdown-doc\s+:where\((?:[^)]|\n)+\)\s*\{\s*max-width:\s*100%;/m,
    );
});

test('Skill.md document text avoids pretty wrapping gaps', () => {
    assert.match(
        css,
        /\.agent-markdown-doc\s*\{(?:[^}]|\n)*overflow-wrap:\s*break-word;(?:[^}]|\n)*word-break:\s*normal;/m,
    );
    assert.match(
        css,
        /\.agent-markdown-doc p\s*\{(?:[^}]|\n)*text-wrap:\s*wrap;/m,
    );
    assert.match(
        css,
        /\.agent-markdown-doc\s+:where\(a,\s*:not\(pre\)\s*>\s*code\)\s*\{(?:[^}]|\n)*overflow-wrap:\s*anywhere;/m,
    );
});

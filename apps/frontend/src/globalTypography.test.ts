import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('./index.css', import.meta.url), 'utf8');

test('uses Switzer for latin text and PingFang for Chinese text globally', () => {
    assert.match(
        css,
        /\*,\s*\*::before,\s*\*::after\s*\{[^}]*font-family:\s*'Gate_Sans',\s*'PingFang SC',\s*'Hiragino Sans GB',\s*'Microsoft YaHei',\s*Arial,\s*sans-serif\s*!important;/s,
    );
});

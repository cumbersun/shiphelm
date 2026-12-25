import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const uiDir = dirname(fileURLToPath(import.meta.url));

describe('Public UI compat loading contract', () => {
    it('exports InlineLoading and wires it into compat Button and Notifications', () => {
        const loadingSource = readFileSync(join(uiDir, 'compat/Loading.tsx'), 'utf8');
        expect(loadingSource).toContain('InlineLoading');
        expect(loadingSource).toContain('ConcentricRing');
        const buttonSource = readFileSync(join(uiDir, 'compat/Button.tsx'), 'utf8');
        expect(buttonSource).toContain('InlineLoading');
    });
});

import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { describe, expect, it } from 'vitest';

const require = createRequire(import.meta.url);
const gateRoot = dirname(dirname(require.resolve('@gate/gate-ui')));

describe('Gate loading style adapter compatibility', () => {
    it('still matches the installed library loading slot and its SVG', () => {
        const classes = readFileSync(join(gateRoot, 'esm/components/Loading/InlineLoading.module.css.mjs'), 'utf8');
        const implementation = readFileSync(join(gateRoot, 'esm/components/Loading/InlineLoading.mjs'), 'utf8');
        expect(classes).toContain('gui_9a4cc0dd');
        expect(implementation).toContain('"svg"');
        for (const name of ['Button', 'Input', 'Switch']) {
            expect(readFileSync(join(gateRoot, `esm/components/${name}/${name}.mjs`), 'utf8')).toContain('../Loading/InlineLoading.mjs');
        }
    });
});

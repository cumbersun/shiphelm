import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./SpaceSkillManagementTab.tsx', import.meta.url), 'utf8');

test('skill history note wraps very long unbroken text', () => {
    assert.match(
        source,
        /className="mt-1 max-w-full whitespace-pre-wrap break-all text-\[12px\] leading-5 text-\[var\(--app-text-secondary\)\]"/,
    );
});

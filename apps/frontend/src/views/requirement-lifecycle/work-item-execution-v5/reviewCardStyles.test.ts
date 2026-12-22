import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const infoReviewSource = readFileSync(
    new URL('./RequirementInfoReviewWorkspace.tsx', import.meta.url),
    'utf8',
);
const qualityReviewSource = readFileSync(
    new URL('./RequirementQualityReviewWorkspace.tsx', import.meta.url),
    'utf8',
);
const processingOverlaySource = readFileSync(
    new URL('./ReviewProcessingOverlay.tsx', import.meta.url),
    'utf8',
);

test('review workspace cards render without shadows', () => {
    assert.doesNotMatch(
        infoReviewSource,
        /<section className="[^"]*shadow-/,
    );
    assert.doesNotMatch(
        qualityReviewSource,
        /shadow-\[0_0_1px_var\(--app-shadow-soft\),0_3px_6px_var\(--app-shadow-soft\)\]/,
    );
});

test('review processing card uses a border without a shadow', () => {
    assert.match(
        processingOverlaySource,
        /className="flex flex-col items-center gap-3 rounded-\[8px\] border border-solid border-\[var\(--color-line-border-subtle,#f2f3f4\)\] bg-white px-6 py-5"/,
    );
    assert.doesNotMatch(
        processingOverlaySource,
        /bg-white px-6 py-5 shadow-/,
    );
});

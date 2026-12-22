import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./GatewayProxyPanel.tsx', import.meta.url), 'utf8');

test('sidebar proxy status uses Badge with existing color logic', () => {
    assert.match(source, /import \{[^}]*\bBadge\b[^}]*\} from '@gate\/gate-ui';/);
    assert.match(source, /dotColor: 'var\(--app-warning,#f79009\)'/);
    assert.match(source, /dotColor: 'var\(--color-function-hot,#F7594B\)'/);
    assert.match(source, /dotColor: 'var\(--color-function-success,#2BC235\)'/);
    assert.match(source, /dotColor: 'var\(--color-text-text-error,#F7594B\)'/);
    assert.match(source, /const statusDotColor = upgradeNotice \? 'var\(--app-warning\)' : meta\.dotColor;/);
    assert.match(source, /const statusDot = upgradeNotice \? 'bg-\[var\(--app-warning\)\]' : meta\.dot;/);
    assert.match(source, /<Badge\s*label=""\s*type="icon-dot"\s*className="absolute right-0 top-0"[\s\S]*?'--gui-badge-base-dot-h': '8px',[\s\S]*?'--gui-badge-icon-dot-bg': model\.statusDotColor,[\s\S]*?'--gui-badge-icon-dot-border-c': 'var\(--color-layer-1,#fff\)'/);
    assert.doesNotMatch(source, /<span className=\{`absolute right-0 top-0 size-2 rounded-full border-2/);
});

test('installed tool status dots use gateway connection color', () => {
    assert.match(source, /<span className=\{`size-1\.5 shrink-0 rounded-full \$\{statusDot\}`\} \/>/);
    assert.doesNotMatch(source, /size-1\.5 shrink-0 rounded-full bg-\[var\(--tag01,#288f30\)\]/);
});

test('sidebar gateway popover stays above page drawers', () => {
    assert.match(source, /zIndex: APP_OVERLAY_Z_INDEX\.globalNavigation/);
    assert.doesNotMatch(source, /zIndex=\{10\}/);
});

// Configuration flow, commands and menu interactions are covered by the adjacent React tests.

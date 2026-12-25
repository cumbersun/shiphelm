import assert from 'node:assert/strict';
import test from 'node:test';
import {
    cx,
    extractStyleShorthands,
    mergeStyles,
    toCssSize,
    toRadiusCss,
} from './styleProps.ts';

test('cx joins truthy class names and ignores falsy entries', () => {
    assert.equal(cx('a', false, null, undefined, '', 'b', 'c'), 'a b c');
    assert.equal(cx(undefined, false), '');
});

test('toCssSize formats finite numbers as px and preserves non-empty strings', () => {
    assert.equal(toCssSize(24), '24px');
    assert.equal(toCssSize(0), '0px');
    assert.equal(toCssSize('65%'), '65%');
    assert.equal(toCssSize(' 2rem '), '2rem');
    assert.equal(toCssSize('   '), undefined);
    assert.equal(toCssSize(Number.NaN), undefined);
    assert.equal(toCssSize(undefined), undefined);
});

test('toRadiusCss maps pill numbers and semantic tokens', () => {
    assert.equal(toRadiusCss(6), '6px');
    assert.equal(toRadiusCss(99), '9999px');
    assert.equal(toRadiusCss(999), '9999px');
    assert.equal(toRadiusCss('sm'), '6px');
    assert.equal(toRadiusCss('full'), '9999px');
    assert.equal(toRadiusCss('999px'), '999px');
});

test('extractStyleShorthands converts Gate/Mantine shorthand props to CSSProperties', () => {
    const style = extractStyleShorthands({
        h: 32,
        w: '100%',
        px: 12,
        fz: 13,
        fw: 500,
        radius: 99,
        bg: 'var(--color-cmpt-button-primary)',
        c: 'var(--color-text-inverse-primary)',
    });
    assert.deepEqual(style, {
        height: '32px',
        width: '100%',
        paddingInline: '12px',
        fontSize: '13px',
        fontWeight: 500,
        borderRadius: '9999px',
        background: 'var(--color-cmpt-button-primary)',
        color: 'var(--color-text-inverse-primary)',
    });
});

test('mergeStyles overlays later style objects without mutating inputs', () => {
    const a = { height: '28px', color: 'red' };
    const b = { color: 'blue', padding: '4px' };
    assert.deepEqual(mergeStyles(a, undefined, false, b), {
        height: '28px',
        color: 'blue',
        padding: '4px',
    });
    assert.equal(a.color, 'red');
    assert.equal(mergeStyles(undefined, null, false), undefined);
});

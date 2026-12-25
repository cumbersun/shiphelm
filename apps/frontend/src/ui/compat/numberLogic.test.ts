import assert from 'node:assert/strict';
import test from 'node:test';
import {
    clampNumber,
    parseNumberInputValue,
    resolveDecimalScale,
    roundToScale,
    sanitizeNumericText,
    stepNumberValue,
} from './numberLogic.ts';

test('resolveDecimalScale respects allowDecimal=false and precision/decimalScale', () => {
    assert.equal(resolveDecimalScale({ allowDecimal: false, precision: 2 }), 0);
    assert.equal(resolveDecimalScale({ decimalScale: 3, precision: 1 }), 3);
    assert.equal(resolveDecimalScale({ precision: 2 }), 2);
    assert.equal(resolveDecimalScale({}), undefined);
});

test('sanitizeNumericText strips invalid characters and enforces decimal/negative rules', () => {
    assert.equal(sanitizeNumericText('abc-12.34.56xyz'), '-12.3456');
    assert.equal(sanitizeNumericText('-12.34', { allowNegative: false }), '12.34');
    assert.equal(sanitizeNumericText('12.99', { allowDecimal: false }), '1299');
    assert.equal(sanitizeNumericText('12.3456', { decimalScale: 2 }), '12.34');
});

test('parseNumberInputValue returns intermediate string tokens or finite numbers', () => {
    assert.equal(parseNumberInputValue(''), '');
    assert.equal(parseNumberInputValue('-'), '-');
    assert.equal(parseNumberInputValue('42'), 42);
    assert.equal(parseNumberInputValue('3.1415', { precision: 2 }), 3.14);
});

test('clampNumber and roundToScale enforce bounds and precision', () => {
    assert.equal(clampNumber(120, 0, 100), 100);
    assert.equal(clampNumber(-5, 0, 100), 0);
    assert.equal(clampNumber(50, 0, 100), 50);
    assert.equal(roundToScale(1.005, 2), 1.01);
});

test('stepNumberValue increments/decrements with min/max clamping and precision', () => {
    assert.equal(stepNumberValue(10, 1, { step: 5, min: 0, max: 12 }), 12);
    assert.equal(stepNumberValue(2, -1, { step: 5, min: 0, max: 12 }), 0);
    assert.equal(stepNumberValue('', 1, { step: 1, min: 1 }), 2);
    assert.equal(stepNumberValue(0.1, 1, { step: 0.2, precision: 1 }), 0.3);
});

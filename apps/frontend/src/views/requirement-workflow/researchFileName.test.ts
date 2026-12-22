import assert from 'node:assert/strict';
import { test } from 'node:test';
import { researchFileName } from './researchFileName';

test('CoSignal downloads use the material title and retain the archived file extension', () => {
    const hash = 'a'.repeat(64);
    assert.equal(researchFileName('首页调研 · 17:30:49', `reports/${hash}.html`), '首页调研 · 17_30_49.html');
    assert.equal(researchFileName('全部截图 ZIP', `reports/${hash}.zip`), '全部截图 ZIP.zip');
    assert.equal(researchFileName('首页/资产.PNG', `assets/${hash}.png`), '首页_资产.PNG');
});

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { JSDOM } from 'jsdom';

const html = readFileSync(new URL('../../index.html', import.meta.url), 'utf8');

for (const saved of ['light', 'dark', null, 'invalid']) {
    test(`applies the saved theme before the application loads: ${saved}`, () => {
        const dom = new JSDOM(html, {
            url: 'http://localhost/',
            runScripts: 'dangerously',
            beforeParse(window) {
                if (saved !== null) window.localStorage.setItem('aicp-theme-mode', saved);
            },
        });
        const expected = saved === 'dark' ? 'dark' : 'light';
        assert.equal(dom.window.document.documentElement.dataset.theme, expected);
        assert.equal(dom.window.document.documentElement.style.colorScheme, expected);
        // Module scripts have not run: even the empty app shell has the correct theme.
        assert.equal(dom.window.document.getElementById('root')?.childElementCount, 0);
        dom.window.close();
    });
}

test('uses light mode when browser storage is unavailable', () => {
    const dom = new JSDOM(html, {
        url: 'http://localhost/',
        runScripts: 'dangerously',
        beforeParse(window) {
            Object.defineProperty(window, 'localStorage', { get() { throw new Error('Storage blocked'); } });
        },
    });
    assert.equal(dom.window.document.documentElement.dataset.theme, 'light');
    dom.window.close();
});

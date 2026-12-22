import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(
    new URL('./FloatingAgentButton.tsx', import.meta.url),
    'utf8',
);
const styles = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');

test('uses the Figma-sized clipped frame with the same mascot crop as the overlay avatar', () => {
    assert.match(source, /role="button"/);
    assert.match(source, /tabIndex=\{0\}/);
    assert.doesNotMatch(source, /<button/);
    assert.match(source, /h-\[48px\] w-\[48px\]/);
    assert.match(source, /absolute left-1\/2 top-\[-1px\] h-\[66px\] w-\[66px\]/);
    assert.match(source, /-translate-x-1\/2 object-cover brightness-\[1\.04\]/);
    assert.match(source, /overflow-clip/);
    assert.match(source, /rounded-\[999px\]/);
    assert.match(source, /agent-floating-button/);
    assert.match(source, /shadow-\[0px_4px_14px_0px_rgba\(0,0,0,0\.08\)\]/);
    // T61：吉祥物图标改成 useAbeeIconSrc 这个 hook 在 JS 侧算出 src 的 <img>——
    // 不是纯 CSS 背景图选择器驱动：真实 test 环境实测确认 Chromium 对这批
    // animated WebP 作为 background-image 使用时不会播放，只有 <img src> 才能
    // 正常循环播放。
    assert.match(source, /agent-bee-icon/);
    assert.match(source, /object-cover/);
    assert.match(source, /src=\{iconSrc\}/);
    assert.match(source, /draggable=\{false\}/);
    assert.doesNotMatch(source, /abeeAgentLogoUrl/);
    assert.doesNotMatch(source, /h-\[58px\] w-\[58px\]/);
});

test('uses weekday-specific crops for Monday through Friday', () => {
    assert.match(
        styles,
        /\[data-weekday='mon'\] \.agent-floating-button > \.agent-bee-icon \{\n  top: -8px;\n  width: 66px;\n  height: 66px;\n\}/,
    );
    assert.match(
        styles,
        /\[data-weekday='tue'\] \.agent-floating-button > \.agent-bee-icon \{\n  top: -7px;\n  width: 66px;\n  height: 66px;\n\}/,
    );
    assert.match(
        styles,
        /\[data-weekday='wed'\] \.agent-floating-button > \.agent-bee-icon \{\n  top: -7px;\n  width: 66px;\n  height: 66px;\n\}/,
    );
    assert.match(
        styles,
        /\[data-weekday='thu'\] \.agent-floating-button > \.agent-bee-icon \{\n  top: -1px;\n  width: 66px;\n  height: 66px;\n\}/,
    );
    assert.match(
        styles,
        /\[data-weekday='fri'\] \.agent-floating-button > \.agent-bee-icon \{\n  top: -5px;\n  width: 66px;\n  height: 66px;\n\}/,
    );
    assert.doesNotMatch(styles, /\[data-weekday='weekend'\] \.agent-floating-button/);
});

test('hardcodes the Figma light and dark surface colors', () => {
    assert.match(
        styles,
        /\.agent-floating-button \{\n  background: #484b51;\n  border-color: #2a2f3c;\n\}/,
    );
    assert.match(
        styles,
        /\[data-theme='light'\] \.agent-floating-button \{\n  background: #ffffff;\n  border-color: #f2f3f4;\n\}/,
    );
    assert.match(
        styles,
        /\.agent-floating-button-waiting \{\n  box-shadow: 0 0 0 2px #484b51;\n\}/,
    );
    assert.match(
        styles,
        /\[data-theme='light'\] \.agent-floating-button-waiting \{\n  box-shadow: 0 0 0 2px #ffffff;\n\}/,
    );
});

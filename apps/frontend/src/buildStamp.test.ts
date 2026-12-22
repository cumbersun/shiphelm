import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const viteConfig = readFileSync(new URL('../vite.config.ts', import.meta.url), 'utf8');
const mainSource = readFileSync(new URL('./main.tsx', import.meta.url), 'utf8');

test('build stamp is baked in at build time, in UTC+8', () => {
    // 时区在 Node 侧算好再注入：浏览器时区各不相同，运行期换算等于每台机器看到的不一样
    assert.match(viteConfig, /timeZone: 'Asia\/Shanghai'/);
    assert.match(viteConfig, /__APP_BUILD_TIME_CST__: JSON\.stringify\(resolveBuildTimeCst\(\)\)/);
    assert.match(viteConfig, /__APP_BUILD_NUMBER__: JSON\.stringify\(buildNumber \?\? ''\)/);
});

test('startup log prints the build stamp', () => {
    // 复用已有的那条启动日志，不再多打一行
    assert.match(mainSource, /buildTime: `\$\{__APP_BUILD_TIME_CST__\} \(UTC\+8\)`/);
    assert.match(mainSource, /buildNumber: __APP_BUILD_NUMBER__ \|\| '-'/);
    assert.match(mainSource, /buildEnv: __APP_BUILD_ENV__/);
});

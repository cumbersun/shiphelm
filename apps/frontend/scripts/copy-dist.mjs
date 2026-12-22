// 构建后置脚本：把 Vite 产物 dist/ 复制到 CDN 上传目录。
// ./build 是 gate-ci-toolkit upload 的上传根目录，其下的相对路径即 COS key，
// 因此本地产物必须落在与 vite.config.ts 一致的目录结构下。
//
// 用法：node ./scripts/copy-dist.mjs --env=test --lane=laneName --buildNumber=11943
// pre / prod 使用 ./build/cdn/fe/<env>-<buildNumber>/。
// 其他带 env 的构建仍沿用 ./build/cdn/fe/<lane>-<env>-<buildNumber>/。
// env 为空时（本地默认构建）产物无 CDN base，只复制到 ./build/dist/。

import fs from 'node:fs';
import path from 'node:path';

function parseArgs(argv) {
    const args = {};
    for (const arg of argv.slice(2)) {
        const match = /^--([^=]+)=(.*)$/.exec(arg);
        if (match) {
            args[match[1]] = match[2];
        }
    }
    return args;
}

function fail(message) {
    console.error(`[copy-dist] ${message}`);
    process.exit(1);
}

const args = parseArgs(process.argv);
const env = args.env?.trim();
const lane = args.lane?.trim();
const buildNumber = args.buildNumber?.trim();

const normalizedEnv = env === 'production' ? 'prod' : env;
const useEnvOnlyCdn = normalizedEnv === 'pre' || normalizedEnv === 'prod';

if (env && !useEnvOnlyCdn && !lane) {
    fail('指定 --env 时必须同时指定 --lane（test 构建仍需要 lane 参与 CDN 路径）');
}
if ((env || lane) && !buildNumber) {
    fail('指定 --env / --lane 时必须同时指定 --buildNumber（用于版本化 CDN 目录）');
}

const cwd = process.cwd();
const sourceDir = path.resolve(cwd, 'dist');
if (!fs.existsSync(sourceDir)) {
    fail(`源目录不存在: ${sourceDir}，请先执行构建生成 dist/`);
}

const targetDir = path.resolve(
    cwd,
    'build',
    env
        ? path.join('cdn', 'fe', useEnvOnlyCdn ? `${normalizedEnv}-${buildNumber}` : `${lane}-${env}-${buildNumber}`)
        : 'dist',
);

fs.rmSync(targetDir, { recursive: true, force: true });
fs.cpSync(sourceDir, targetDir, { recursive: true });

const fileCount = fs.readdirSync(targetDir, { recursive: true }).filter((f) => fs.statSync(path.join(targetDir, f)).isFile()).length;
console.log(`[copy-dist] ${sourceDir} -> ${targetDir} (${fileCount} 个文件)`);

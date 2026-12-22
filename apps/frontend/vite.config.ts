import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'path';
import { createWebProBootstrapScript } from './src/lib/webpro/bootstrap';
import { createDocumentTitleScript } from './src/utils/documentTitle';

const CDN_HOSTS: Record<string, string> = {
    test: 'https://gate-codriver-test.gatexsecurity.com/',
    prod: 'https://gate-codriver.gatexsecurity.com/',
    pre: 'https://gate-codriver-pre.gatexsecurity.com/',
};

function getNodeModulePackageName(id: string) {
    const normalizedId = id.replace(/\\/g, '/');
    const nodeModulesIndex = normalizedId.lastIndexOf('/node_modules/');
    if (nodeModulesIndex === -1) return null;

    const modulePath = normalizedId.slice(nodeModulesIndex + '/node_modules/'.length);
    const [scopeOrName, packageName] = modulePath.split('/');

    if (!scopeOrName) return null;
    return scopeOrName.startsWith('@') && packageName ? `${scopeOrName}/${packageName}` : scopeOrName;
}

function manualChunks(id: string) {
    const packageName = getNodeModulePackageName(id);
    if (!packageName) return undefined;

    if (['react', 'react-dom', 'react-router', 'react-router-dom', 'scheduler'].includes(packageName)) {
        return 'vendor-react';
    }

    if (['@tanstack/react-query', 'ahooks', 'axios', 'dayjs', 'zod', 'zustand'].includes(packageName)) {
        return 'vendor-data';
    }

    if (
        ['react-markdown', 'remark-gfm', 'rehype-sanitize', 'unified'].includes(packageName) ||
        packageName.startsWith('hast-util-') ||
        packageName.startsWith('mdast-util-') ||
        packageName.startsWith('micromark')
    ) {
        return 'vendor-markdown';
    }

    return undefined;
}

/**
 * 构建时刻（UTC+8）。测试环境经常分不清页面跑的是哪一次构建——把时间戳编进产物，
 * 启动日志里直接打出来，刷新一看就知道有没有拿到新版本。
 * 在 Node 侧算好再注入，浏览器里不需要再做时区换算。
 */
function resolveBuildTimeCst(): string {
    return new Date().toLocaleString('zh-CN', {
        timeZone: 'Asia/Shanghai',
        hour12: false,
        year: 'numeric', month: '2-digit', day: '2-digit',
        hour: '2-digit', minute: '2-digit', second: '2-digit',
    }).replace(/\//g, '-');
}

// https://vitejs.dev/config/
export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, process.cwd(), '');
    const buildEnv = process.env.env?.trim();
    const buildLane = process.env.lane?.trim();
    const buildNumber = process.env.BUILD_NUMBER?.trim();
    const cdnEnv = buildEnv === 'production' ? 'prod' : buildEnv;
    const cdnHost = cdnEnv ? CDN_HOSTS[cdnEnv] : undefined;
    const cdnPath =
        buildEnv && buildNumber
            ? buildEnv === 'pre' || buildEnv === 'prod' || buildEnv === 'production'
                ? `${cdnEnv}-${buildNumber}`
                : buildLane
                  ? `${buildLane}-${buildEnv}-${buildNumber}`
                  : undefined
            : undefined;

    const base = cdnHost && cdnPath ? `${cdnHost}cdn/fe/${cdnPath}/` : undefined;
    return {
        base,
        plugins: [react(), {
            name: 'codrive-document-title',
            transformIndexHtml: () => [{
                tag: 'script',
                children: createDocumentTitleScript(buildEnv ?? mode),
                injectTo: 'head' as const,
            }],
        }, {
            name: 'codrive-webpro',
            apply: 'build',
            transformIndexHtml: {
                order: 'pre',
                handler: () => {
                    const script = createWebProBootstrapScript(buildEnv ?? mode);
                    return script ? [{ tag: 'script', children: script, injectTo: 'head-prepend' as const }] : [];
                },
            },
        }],
        define: {
            __APP_BUILD_TIME_CST__: JSON.stringify(resolveBuildTimeCst()),
            __APP_BUILD_NUMBER__: JSON.stringify(buildNumber ?? ''),
            __APP_BUILD_ENV__: JSON.stringify(buildEnv ?? mode),
        },
        optimizeDeps: {
            include: [
                'mind-elixir',
                'react',
                'react-dom',
                'react-router-dom',
                'antd',
                '@ant-design/icons',
                '@gate/gate-ui',
                '@dnd-kit/react',
                '@tanstack/react-query',
                '@monaco-editor/react',
                '@milkdown/crepe',
                '@wangeditor/editor',
                '@wangeditor/editor-for-react',
                // UMD 产物，且 package.json 的 module 字段也指向它，必须经预构建转成 ESM
                '@wangeditor/plugin-md',
                'unified',
                'remark-parse',
                'remark-rehype',
                'rehype-stringify',
                '@domternal/core',
                '@domternal/react',
                '@domternal/extension-block-controls',
                '@domternal/extension-mention',
                '@domternal/extension-markdown',
                '@domternal/extension-image',
                '@domternal/extension-table',
                // 两套富文本内核在同一批次预构建，避免新增依赖时旧缓存混用 ProseMirror 实例。
                '@tiptap/core',
                '@tiptap/react',
                '@tiptap/starter-kit',
                '@tiptap/extension-image',
                '@tiptap/extension-list',
                '@tiptap/extension-table',
                '@tiptap/extension-placeholder',
                '@tiptap/extension-text-align',
                '@tiptap/extension-text-style',
                '@xterm/xterm',
                '@xterm/addon-fit',
                'ahooks',
                'axios',
                'dayjs',
                'zustand',
                'zod',
                'i18next',
                'react-i18next',
                'i18next-browser-languagedetector',
                'i18next-http-backend',
                'lucide-react',
                'react-markdown',
                'remark-gfm',
                'rehype-sanitize',
                'dompurify',
                'jszip',
                'streamdown',
            ],
        },
        resolve: {
            dedupe: ['react', 'react-dom'],
            alias: {
                react: path.resolve(__dirname, './node_modules/react'),
                'react-dom': path.resolve(__dirname, './node_modules/react-dom'),
                '@': path.resolve(__dirname, './src'),
            },
        },
        build: {
            chunkSizeWarningLimit: 650,
            rollupOptions: {
                output: {
                    manualChunks,
                },
            },
        },
        server: {
            host: 'dev.gatexsecurity.com',
            allowedHosts: ['.gatexsecurity.com'],
            proxy: {
                '/api': {
                    target: env.VITE_API_PROXY_TARGET || 'https://gate-aicp-dev.gatexsecurity.com',
                    changeOrigin: true,
                    cookieDomainRewrite: { '*': '.gatexsecurity.com' },
                    rewrite: (path) => path.replace(/^\/api/, '/api'),
                    bypass(req, res, options) {
                        const proxyUrl = new URL(options.rewrite ? options.rewrite(req.url || '') : (req.url || ''), (options.target) as string)?.href || '';
                        console.log(proxyUrl);
                        req.headers['x-req-proxyUrl'] = proxyUrl;
                        res?.setHeader('x-res-proxyUrl', proxyUrl);
                    },
                },
                // T2：limen 对话链路走 backend 薄代理（现为 /api/abee/limen/*，T1），
                // 已并入上面 '/api' 代理规则（同一个后端 + cookieDomainRewrite），无需独立条目。
                '/ai': {
                    target: 'http://localhost:3001',
                    changeOrigin: true,
                },
            },
        },
    };
});

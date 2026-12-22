import React from 'react';
import { installWebProAuthSync } from './lib/webpro';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import dayjs from 'dayjs';
import 'dayjs/locale/zh-cn';
// Gate UI：文档要求在应用入口引入全局样式与组件样式
// http://34.150.101.231:39010/docusaurus/getting-started/installation/
import '@gate/gate-ui/styles/global.css';
import '@gate/gate-ui/styles/h5-global.css';
import '@gate/gate-ui/styles.css';
import '@gate/popover/styles.css';
import '@gate/date/styles.css';
// @gate/theme 设计 token：供 Tailwind preset 中的 bg-core-* / text-text-* / spacing 等 class 解析 CSS 变量
import '@gate/theme/css/v5/colors.css';
import '@gate/theme/css/v5/spacing.css';
import '@gate/theme/css/common/fonts.css';
import './i18n';
import App from './App';
import './index.css';
import './ui/detailSurfaceTheme.css';
import './ui/detailDrawerHeader.css';
import { installGlobalErrorListeners } from './utils/globalErrorListeners';

// antd 日期组件底层用 dayjs 渲染面板文案；需显式把 dayjs 全局 locale 设为 zh-cn，
// 否则月份/星期面板会回退英文（ConfigProvider 的 zhCN 只管组件外壳，不改 dayjs）。
dayjs.locale('zh-cn');

installWebProAuthSync();
installGlobalErrorListeners();

const startupSearchParams = new URLSearchParams(window.location.search);
console.info('[aicp] frontend startup', {
    buildTime: `${__APP_BUILD_TIME_CST__} (UTC+8)`,
    buildNumber: __APP_BUILD_NUMBER__ || '-',
    buildEnv: __APP_BUILD_ENV__,
    lane: startupSearchParams.get('lane') ?? 'default',
    mode: import.meta.env.MODE,
    baseUrl: import.meta.env.BASE_URL,
    apiBaseUrl: (import.meta.env.VITE_API_BASE_URL as string | undefined) ?? '',
    pathname: window.location.pathname,
    search: window.location.search,
});

const queryClient = new QueryClient({
    defaultOptions: {
        queries: {
            refetchOnWindowFocus: false,
            retry: 1,
        },
    },
});

const Root = () => (
    <React.StrictMode>
        <QueryClientProvider client={queryClient}>
            <App />
        </QueryClientProvider>
    </React.StrictMode>
);

createRoot(document.getElementById('root')!).render(<Root />);

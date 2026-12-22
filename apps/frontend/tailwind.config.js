import defaultTheme from 'tailwindcss/defaultTheme.js';
import defaultColors from 'tailwindcss/colors.js';
import { colors as gateColors, spacing as gateSpacing, tailwindPresetV3 } from '@gate/theme/tailwind/tw3/tailwind.config';

const spacing = {
    ...defaultTheme.spacing,
    ...gateSpacing,
};

const borderRadius = {
    ...defaultTheme.borderRadius,
    ...spacing,
    'tag-pill': '999px',
};

const deprecatedColorAliases = new Set(['lightBlue', 'warmGray', 'trueGray', 'coolGray', 'blueGray']);
const tailwindColors = Object.fromEntries(
    Object.keys(defaultColors)
        .filter((colorName) => !deprecatedColorAliases.has(colorName))
        .map((colorName) => [colorName, defaultColors[colorName]]),
);

const colors = {
    ...tailwindColors,
    ...gateColors,
};

/** @type {import('tailwindcss').Config} */
export default {
    // 与 antd / Gate UI 并存，关闭 Tailwind 全局 reset，避免冲掉业务样式
    corePlugins: {
        preflight: false,
    },
    content: [
        './index.html',
        './src/**/*.{js,ts,jsx,tsx,mdx}',
        './node_modules/streamdown/dist/*.js',
    ],
    presets: [tailwindPresetV3],
    theme: {
        // Gate token 优先，Tailwind 默认刻度作为 fallback（如 h-7 / w-7 / rounded-md）。
        spacing,
        // Tailwind 默认色板作为 fallback，Gate 色板覆盖同名 key。
        colors,
        // Gate design：圆角数字刻度与 spacing 对齐（rounded-1 / rounded-2 …），语义圆角保留 Tailwind 默认值。
        borderRadius,
        extend: {
            screens: {
                xs: '375.1px',
                sm: '768.1px',
                md: '1024.1px',
                lg: '1248.1px',
                xlg: '1440.1px',
                xxlg: '1680.1px',
                xl: '1920.1px',
                uhd: '2560.1px',
            },
            // 业务侧 Tag token（与 index.css CSS 变量对齐）
            colors: {
                tag: {
                    status: {
                        success: {
                            bg: 'var(--tag-status-success-bg)',
                            fg: 'var(--tag-status-success-fg)',
                            border: 'var(--tag-status-success-border)',
                        },
                        warning: {
                            bg: 'var(--tag-status-warning-bg)',
                            fg: 'var(--tag-status-warning-fg)',
                            border: 'var(--tag-status-warning-border)',
                        },
                        muted: {
                            bg: 'var(--tag-status-muted-bg)',
                            fg: 'var(--tag-status-muted-fg)',
                            border: 'var(--tag-status-muted-border)',
                        },
                    },
                    priority: {
                        p0: {
                            bg: 'var(--tag-priority-p0-bg)',
                            fg: 'var(--tag-priority-p0-fg)',
                        },
                        p1: {
                            bg: 'var(--tag-priority-p1-bg)',
                            fg: 'var(--tag-priority-p1-fg)',
                        },
                        p2: {
                            bg: 'var(--tag-priority-p2-bg)',
                            fg: 'var(--tag-priority-p2-fg)',
                        },
                        p3: {
                            bg: 'var(--tag-priority-p3-bg)',
                            fg: 'var(--tag-priority-p3-fg)',
                        },
                    },
                    category: {
                        cyan: {
                            bg: 'var(--tag-category-cyan-bg)',
                            fg: 'var(--tag-category-cyan-fg)',
                        },
                        teal: {
                            bg: 'var(--tag-category-teal-bg)',
                            fg: 'var(--tag-category-teal-fg)',
                        },
                        green: {
                            bg: 'var(--tag-category-green-bg)',
                            fg: 'var(--tag-category-green-fg)',
                        },
                        purple: {
                            bg: 'var(--tag-category-purple-bg)',
                            fg: 'var(--tag-category-purple-fg)',
                        },
                        indigo: {
                            bg: 'var(--tag-category-indigo-bg)',
                            fg: 'var(--tag-category-indigo-fg)',
                        },
                        olive: {
                            bg: 'var(--tag-category-olive-bg)',
                            fg: 'var(--tag-category-olive-fg)',
                        },
                        amber: {
                            bg: 'var(--tag-category-amber-bg)',
                            fg: 'var(--tag-category-amber-fg)',
                        },
                        pink: {
                            bg: 'var(--tag-category-pink-bg)',
                            fg: 'var(--tag-category-pink-fg)',
                        },
                        slate: {
                            bg: 'var(--tag-category-slate-bg)',
                            fg: 'var(--tag-category-slate-fg)',
                        },
                    },
                    mono: {
                        brand: {
                            bg: 'var(--tag-mono-brand-bg)',
                            fg: 'var(--tag-mono-brand-fg)',
                        },
                        space: {
                            bg: 'var(--tag-mono-space-bg)',
                            fg: 'var(--tag-mono-space-fg)',
                        },
                        endpoint: {
                            bg: 'var(--tag-mono-endpoint-bg)',
                            fg: 'var(--tag-mono-endpoint-fg)',
                        },
                    },
                    icon: {
                        department: {
                            bg: 'var(--tag-icon-department-bg)',
                            fg: 'var(--tag-icon-department-fg)',
                        },
                        organization: {
                            bg: 'var(--tag-icon-organization-bg)',
                            fg: 'var(--tag-icon-organization-fg)',
                        },
                        personal: {
                            bg: 'var(--tag-icon-personal-bg)',
                            fg: 'var(--tag-icon-personal-fg)',
                        },
                        context: {
                            bg: 'var(--tag-icon-context-bg)',
                            fg: 'var(--tag-icon-context-fg)',
                        },
                    },
                },
            },
            spacing: {
                'tag-default': '24px',
                'tag-icon': '28px',
                'tag-x': '8px',
                'tag-y': '4px',
                'tag-gap': '4px',
                'tag-icon-size': '14px',
                'tag-chevron': '12px',
            },
            fontFamily: {
                tag: ['Switzer', 'Inter', 'system-ui', 'sans-serif'],
            },
            fontSize: {
                tag: ['12px', { lineHeight: '1.3' }],
            },
        },
    },
    plugins: [],
    blocklist: ['container', 'collapse'],
};

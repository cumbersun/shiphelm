import type { Config } from 'tailwindcss';
export default {
    content: ['./index.html', './src/**/*.{ts,tsx}'],
    theme: {
        extend: {
            colors: {
                'muted-foreground': 'hsl(var(--muted-foreground))',
                'primary-foreground': 'hsl(var(--primary-foreground))',
                'destructive-foreground': 'hsl(var(--destructive-foreground))',
                accent: 'hsl(var(--control-hover))',
                'accent-foreground': 'hsl(var(--foreground))',
                secondary: 'hsl(var(--muted))',
                'secondary-foreground': 'hsl(var(--foreground))',
                ...Object.fromEntries(['background','foreground','card','muted','border','input','ring','primary','destructive','sidebar'].map(key => [key, `hsl(var(--${key}))`])),
            },
            fontSize: Object.fromEntries(
                ['caption', 'ui', 'body', 'reading', 'section', 'title', 'dialog', 'display'].map((key) => [
                    key, [`var(--text-${key})`, { lineHeight: `var(--leading-${key})` }],
                ]),
            ),
            borderRadius: {
                lg: 'var(--radius)',
                md: 'calc(var(--radius) - 2px)',
                sm: 'calc(var(--radius) - 4px)',
            },
        },
    },
    plugins: [],
} satisfies Config;

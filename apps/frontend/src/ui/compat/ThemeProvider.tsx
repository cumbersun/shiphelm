import {
    createContext,
    useContext,
    useMemo,
    type CSSProperties,
    type ReactNode,
} from 'react';

export type CompatColorScheme = 'light' | 'dark';

export interface CompatThemeConfig {
    colorScheme?: CompatColorScheme;
    other?: {
        lang?: string;
        [key: string]: unknown;
    };
    [key: string]: unknown;
}

export interface ThemeProviderProps {
    theme?: CompatThemeConfig;
    defaultColorScheme?: CompatColorScheme;
    forceColorScheme?: CompatColorScheme;
    className?: string;
    style?: CSSProperties;
    children?: ReactNode;
}

export interface CompatThemeContextValue {
    theme: CompatThemeConfig;
    colorScheme: CompatColorScheme;
    dir: 'ltr' | 'rtl';
}

const RTL_LANG_PREFIXES = ['ar', 'he', 'fa', 'ur'];

function resolveDirection(lang: unknown): 'ltr' | 'rtl' {
    if (typeof lang !== 'string') return 'ltr';
    const normalized = lang.trim().toLowerCase();
    return RTL_LANG_PREFIXES.some((prefix) => normalized === prefix || normalized.startsWith(`${prefix}-`))
        ? 'rtl'
        : 'ltr';
}

function readDocumentColorScheme(): CompatColorScheme {
    if (typeof document === 'undefined') return 'light';
    if (document.documentElement.dataset.theme === 'dark') return 'dark';
    if (document.body?.classList.contains('classic-dark')) return 'dark';
    return 'light';
}

const DEFAULT_CONTEXT: CompatThemeContextValue = {
    theme: {},
    colorScheme: 'light',
    dir: 'ltr',
};

const CompatThemeContext = createContext<CompatThemeContextValue>(DEFAULT_CONTEXT);

export function useCompatTheme(): CompatThemeContextValue {
    return useContext(CompatThemeContext);
}

/**
 * Public ThemeProvider compatible with the legacy UI ThemeProvider API.
 * Inherits parent theme context when nested and aligns with ShipHelm CSS theme tokens
 * (`[data-theme='light'|'dark']` / `.classic-dark`).
 */
export function ThemeProvider({
    theme,
    defaultColorScheme,
    forceColorScheme,
    className,
    style,
    children,
}: ThemeProviderProps) {
    const parent = useContext(CompatThemeContext);

    const value = useMemo<CompatThemeContextValue>(() => {
        const mergedOther = {
            ...(parent.theme.other ?? {}),
            ...(theme?.other ?? {}),
        };
        const mergedTheme: CompatThemeConfig = {
            ...parent.theme,
            ...(theme ?? {}),
            other: mergedOther,
        };
        const colorScheme: CompatColorScheme =
            forceColorScheme ??
            theme?.colorScheme ??
            defaultColorScheme ??
            parent.theme.colorScheme ??
            readDocumentColorScheme();
        const dir = resolveDirection(mergedOther.lang);

        return {
            theme: mergedTheme,
            colorScheme,
            dir,
        };
    }, [parent, theme, defaultColorScheme, forceColorScheme]);

    const shouldWrap = Boolean(className || style || forceColorScheme);

    return (
        <CompatThemeContext.Provider value={value}>
            {shouldWrap ? (
                <div
                    className={className}
                    style={style}
                    dir={value.dir}
                    data-theme={forceColorScheme}
                >
                    {children}
                </div>
            ) : (
                children
            )}
        </CompatThemeContext.Provider>
    );
}

/**
 * Markdown persistence for inline text color and highlight.
 *
 * The Domternal markdown serializer has no mapping for the `textStyle` mark
 * (it drops color/highlight silently), so colored runs are persisted as
 * reserved link destinations — the same technique used for activity mentions
 * (`[@name](#activity-mention-<id>)`). A generic Markdown renderer still sees
 * an inert fragment link, while our renderer and editor hydrate the payload
 * back into real color marks.
 */

export type ActivityColorAttrs = {
    color?: string | null;
    colorToken?: string | null;
    backgroundColor?: string | null;
    backgroundColorToken?: string | null;
};

const activityColorHrefPrefix = '#activity-color-';

/** Domternal light-theme token colors (mirrors `@domternal/theme` `.dm-editor` base). */
const ACTIVITY_TEXT_TOKEN_COLORS: Record<string, string> = {
    gray: '#787774',
    brown: '#976d57',
    orange: '#cc782f',
    yellow: '#c29343',
    green: '#548164',
    blue: '#487ca5',
    purple: '#8a67ab',
    pink: '#b35488',
    red: '#c4554d',
};

/** Domternal light-theme background tokens (mirrors `@domternal/theme` `.dm-editor` base). */
const ACTIVITY_BG_TOKEN_COLORS: Record<string, string> = {
    gray: '#f1f1ef',
    brown: '#f3eeee',
    orange: '#f8ecdf',
    yellow: '#faf3dd',
    green: '#eef3ed',
    blue: '#e9f3f7',
    purple: '#f6f3f8',
    pink: '#f9f2f5',
    red: '#faecec',
};

function encodeValue(value: string) {
    return encodeURIComponent(value);
}

function decodeValue(value: string) {
    try {
        return decodeURIComponent(value);
    } catch {
        return value;
    }
}

export function hasActivityColorAttrs(attrs: ActivityColorAttrs): boolean {
    return Boolean(attrs.color || attrs.colorToken || attrs.backgroundColor || attrs.backgroundColorToken);
}

/** Builds the reserved href used to persist a `textStyle` mark's color payload. */
export function createActivityColorHref(attrs: ActivityColorAttrs): string {
    const parts: string[] = [];
    if (attrs.color) parts.push(`c=${encodeValue(attrs.color)}`);
    if (attrs.colorToken) parts.push(`ct=${encodeValue(attrs.colorToken)}`);
    if (attrs.backgroundColor) parts.push(`bg=${encodeValue(attrs.backgroundColor)}`);
    if (attrs.backgroundColorToken) parts.push(`bgt=${encodeValue(attrs.backgroundColorToken)}`);
    return `${activityColorHrefPrefix}${parts.join('&')}`;
}

/** Returns the color payload only for the reserved activity-color Markdown link syntax. */
export function parseActivityColorHref(href?: string): ActivityColorAttrs | undefined {
    if (!href?.startsWith(activityColorHrefPrefix)) return undefined;
    const raw = href.slice(activityColorHrefPrefix.length);
    if (!raw) return undefined;
    const attrs: ActivityColorAttrs = {};
    for (const part of raw.split('&')) {
        const eq = part.indexOf('=');
        if (eq <= 0) continue;
        const key = part.slice(0, eq);
        const value = decodeValue(part.slice(eq + 1));
        if (key === 'c') attrs.color = value;
        else if (key === 'ct') attrs.colorToken = value;
        else if (key === 'bg') attrs.backgroundColor = value;
        else if (key === 'bgt') attrs.backgroundColorToken = value;
    }
    return Object.keys(attrs).length > 0 ? attrs : undefined;
}

function resolveTokenColor(token?: string | null) {
    if (!token) return undefined;
    const fallback = ACTIVITY_TEXT_TOKEN_COLORS[token];
    if (!fallback) return undefined;
    return `var(--dm-block-text-${token}, ${fallback})`;
}

function resolveTokenBackground(token?: string | null) {
    if (!token) return undefined;
    const fallback = ACTIVITY_BG_TOKEN_COLORS[token];
    if (!fallback) return undefined;
    return `var(--dm-block-bg-${token}, ${fallback})`;
}

/** Inline CSS for a color payload; hex values win over tokens for rendering. */
export function activityColorInlineStyle(attrs: ActivityColorAttrs): Record<string, string> | undefined {
    const style: Record<string, string> = {};
    const textColor = attrs.color ?? resolveTokenColor(attrs.colorToken);
    const backgroundColor = attrs.backgroundColor ?? resolveTokenBackground(attrs.backgroundColorToken);
    if (textColor) style.color = textColor;
    if (backgroundColor) style.backgroundColor = backgroundColor;
    return Object.keys(style).length > 0 ? style : undefined;
}

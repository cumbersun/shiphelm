import type { CSSProperties } from 'react';

export type CssLength = number | string;

export interface CompatStyleShorthandProps {
    w?: CssLength;
    h?: CssLength;
    miw?: CssLength;
    mih?: CssLength;
    maw?: CssLength;
    mah?: CssLength;
    p?: CssLength;
    px?: CssLength;
    py?: CssLength;
    pt?: CssLength;
    pb?: CssLength;
    pl?: CssLength;
    pr?: CssLength;
    m?: CssLength;
    mx?: CssLength;
    my?: CssLength;
    mt?: CssLength;
    mb?: CssLength;
    ml?: CssLength;
    mr?: CssLength;
    fz?: CssLength;
    fw?: CSSProperties['fontWeight'];
    radius?: CssLength;
    bg?: string;
    c?: string;
}

export const FOCUS_RING_CLASS =
    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-accent,#2563eb)] focus-visible:ring-offset-1 focus-visible:ring-offset-[var(--color-bg-primary,var(--app-surface,#ffffff))]';

export function cx(...parts: Array<string | false | null | undefined>): string {
    return parts.filter(Boolean).join(' ');
}

export function toCssSize(value: CssLength | undefined): string | undefined {
    if (value === undefined) return undefined;
    if (typeof value === 'number') {
        return Number.isFinite(value) ? `${value}px` : undefined;
    }
    const trimmed = value.trim();
    return trimmed === '' ? undefined : trimmed;
}

export function toRadiusCss(value: CssLength | undefined): string | undefined {
    if (value === undefined) return undefined;
    if (typeof value === 'number') {
        if (!Number.isFinite(value)) return undefined;
        return value >= 99 ? '9999px' : `${value}px`;
    }
    const trimmed = value.trim();
    if (trimmed === '') return undefined;
    if (trimmed === 'xs') return '4px';
    if (trimmed === 'sm') return '6px';
    if (trimmed === 'md') return '8px';
    if (trimmed === 'lg') return '12px';
    if (trimmed === 'xl') return '16px';
    if (trimmed === 'full' || trimmed === 'pill') return '9999px';
    return trimmed;
}

export function extractStyleShorthands(props: CompatStyleShorthandProps): CSSProperties {
    const out: CSSProperties = {};
    if (props.w !== undefined) out.width = toCssSize(props.w);
    if (props.h !== undefined) out.height = toCssSize(props.h);
    if (props.miw !== undefined) out.minWidth = toCssSize(props.miw);
    if (props.mih !== undefined) out.minHeight = toCssSize(props.mih);
    if (props.maw !== undefined) out.maxWidth = toCssSize(props.maw);
    if (props.mah !== undefined) out.maxHeight = toCssSize(props.mah);
    if (props.p !== undefined) out.padding = toCssSize(props.p);
    if (props.px !== undefined) out.paddingInline = toCssSize(props.px);
    if (props.py !== undefined) out.paddingBlock = toCssSize(props.py);
    if (props.pt !== undefined) out.paddingTop = toCssSize(props.pt);
    if (props.pb !== undefined) out.paddingBottom = toCssSize(props.pb);
    if (props.pl !== undefined) out.paddingLeft = toCssSize(props.pl);
    if (props.pr !== undefined) out.paddingRight = toCssSize(props.pr);
    if (props.m !== undefined) out.margin = toCssSize(props.m);
    if (props.mx !== undefined) out.marginInline = toCssSize(props.mx);
    if (props.my !== undefined) out.marginBlock = toCssSize(props.my);
    if (props.mt !== undefined) out.marginTop = toCssSize(props.mt);
    if (props.mb !== undefined) out.marginBottom = toCssSize(props.mb);
    if (props.ml !== undefined) out.marginLeft = toCssSize(props.ml);
    if (props.mr !== undefined) out.marginRight = toCssSize(props.mr);
    if (props.fz !== undefined) out.fontSize = toCssSize(props.fz);
    if (props.fw !== undefined) out.fontWeight = props.fw;
    if (props.radius !== undefined) out.borderRadius = toRadiusCss(props.radius);
    if (props.bg !== undefined) out.background = props.bg;
    if (props.c !== undefined) out.color = props.c;
    return out;
}

export function mergeStyles(
    ...styles: Array<CSSProperties | undefined | null | false>
): CSSProperties | undefined {
    let merged: CSSProperties | undefined;
    for (const item of styles) {
        if (!item) continue;
        merged = merged ? { ...merged, ...item } : { ...item };
    }
    return merged;
}

import {
    useEffect,
    useState,
    type CSSProperties,
    type HTMLAttributes,
    type ReactNode,
} from 'react';
import { User } from 'lucide-react';
import { cx, mergeStyles, toCssSize, toRadiusCss, type CssLength } from './styleProps';

export type AvatarSize = number | 'xs' | 'sm' | 'md' | 'lg' | 'xl';

export interface AvatarProps extends HTMLAttributes<HTMLDivElement> {
    src?: string | null;
    alt?: string;
    name?: string;
    size?: AvatarSize;
    rounded?: boolean;
    radius?: CssLength;
    color?: string;
    bg?: string;
    autoContrast?: boolean;
    customDefaultImage?: ReactNode;
    customBrokenImage?: ReactNode;
    objectFit?: CSSProperties['objectFit'];
    children?: ReactNode;
}

export interface AvatarGroupProps extends HTMLAttributes<HTMLDivElement> {
    spacing?: CssLength;
    children?: ReactNode;
}

const AVATAR_SIZE_PX: Record<Exclude<AvatarSize, number>, number> = {
    xs: 18,
    sm: 24,
    md: 32,
    lg: 40,
    xl: 56,
};

const AVATAR_PALETTE = [
    '#2563eb',
    '#0284c7',
    '#0d9488',
    '#16a34a',
    '#ca8a04',
    '#ea580c',
    '#dc2626',
    '#9333ea',
    '#4f46e5',
];

function pickColorFromName(name: string): string {
    let hash = 0;
    for (let i = 0; i < name.length; i += 1) {
        hash = (hash * 31 + name.charCodeAt(i)) | 0;
    }
    return AVATAR_PALETTE[Math.abs(hash) % AVATAR_PALETTE.length];
}

function getInitials(name: string): string {
    const trimmed = name.trim();
    if (!trimmed) return '';
    const parts = trimmed.split(/\s+/);
    if (parts.length >= 2) {
        return `${parts[0][0] ?? ''}${parts[1][0] ?? ''}`.toUpperCase();
    }
    // For CJK or single words, take up to 2 characters cleanly
    return trimmed.slice(0, 2).toUpperCase();
}

function AvatarGroup({ spacing = -8, className, style, children, ...rest }: AvatarGroupProps) {
    const gap = toCssSize(spacing) ?? '-8px';
    return (
        <div
            {...rest}
            className={cx('inline-flex items-center [&>*:not(:first-child)]:ml-[var(--avatar-group-spacing)]', className)}
            style={mergeStyles({ '--avatar-group-spacing': gap } as CSSProperties, style)}
        >
            {children}
        </div>
    );
}

/**
 * Public Avatar primitive compatible with the legacy UI Avatar and Avatar.Group API.
 */
function AvatarRoot({
    src,
    alt,
    name,
    size = 'md',
    rounded = true,
    radius,
    color,
    bg,
    autoContrast: _autoContrast,
    customDefaultImage,
    customBrokenImage,
    objectFit = 'cover',
    className,
    style,
    children,
    ...rest
}: AvatarProps) {
    const [imgFailed, setImgFailed] = useState(false);

    useEffect(() => {
        setImgFailed(false);
    }, [src]);

    const px = typeof size === 'number' ? size : AVATAR_SIZE_PX[size] ?? 32;
    const fontSize = Math.max(10, Math.round(px * 0.42));
    const resolvedRadius = radius !== undefined ? toRadiusCss(radius) : rounded ? '9999px' : '6px';
    const hasImage = Boolean(src && !imgFailed);
    const initials = name ? getInitials(name) : '';
    const fallbackBg = bg ?? color ?? (name ? pickColorFromName(name) : 'var(--color-bg-tertiary,#e4e7ec)');
    const fallbackText =
        bg || color || name
            ? '#ffffff'
            : 'var(--color-text-text-secondary,#667085)';

    return (
        <div
            {...rest}
            aria-label={rest['aria-label'] ?? alt ?? name}
            className={cx(
                'inline-flex shrink-0 select-none items-center justify-center overflow-hidden font-medium leading-none',
                className,
            )}
            style={mergeStyles(
                {
                    width: `${px}px`,
                    height: `${px}px`,
                    minWidth: `${px}px`,
                    minHeight: `${px}px`,
                    borderRadius: resolvedRadius,
                    fontSize: `${fontSize}px`,
                    backgroundColor: hasImage ? 'transparent' : fallbackBg,
                    color: hasImage ? undefined : fallbackText,
                },
                style,
            )}
        >
            {hasImage ? (
                <img
                    src={src ?? undefined}
                    alt={alt ?? name ?? ''}
                    onError={() => setImgFailed(true)}
                    className="h-full w-full"
                    style={{ objectFit }}
                />
            ) : children !== undefined ? (
                children
            ) : imgFailed && customBrokenImage !== undefined ? (
                customBrokenImage
            ) : customDefaultImage !== undefined ? (
                customDefaultImage
            ) : initials ? (
                <span>{initials}</span>
            ) : (
                <User size={Math.max(12, Math.round(px * 0.55))} aria-hidden />
            )}
        </div>
    );
}

export const Avatar = Object.assign(AvatarRoot, {
    Group: AvatarGroup,
});

AvatarRoot.displayName = 'CompatAvatar';
AvatarGroup.displayName = 'CompatAvatar.Group';

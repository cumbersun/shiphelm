import type { ReactNode } from 'react';
import agentBotIconUrl from '@/assets/agent-bot-icon.svg';

export const MANAGEMENT_PAGE_HEADER_BORDER_CLASS_NAME = '';
export const MANAGEMENT_PAGE_HEADER_TITLE_CLASS_NAME = 'whitespace-nowrap text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]';

export interface PageHeaderProps {
    title: ReactNode;
    icon?: ReactNode | null;
    iconSrc?: string;
    iconAlt?: string;
    showIcon?: boolean;
    variant?: 'default' | 'management';
    className?: string;
    iconClassName?: string;
    titleClassName?: string;
    leading?: ReactNode;
    titleAddon?: ReactNode;
    actions?: ReactNode;
    children?: ReactNode;
}

export function PageHeader({
    title,
    icon,
    iconSrc = agentBotIconUrl,
    iconAlt = '',
    showIcon = true,
    variant = 'default',
    className,
    iconClassName,
    titleClassName,
    leading,
    titleAddon,
    actions,
    children,
}: PageHeaderProps) {
    const decorative = iconAlt.length === 0;
    const isManagement = variant === 'management';
    const shouldShowIcon = showIcon && icon !== null;

    return (
        <div className={`flex shrink-0 flex-col items-start bg-[var(--color-bg-primary,var(--app-surface))] ${isManagement ? 'h-[50px] justify-center px-4 py-0' : 'px-4 py-4'}${className ? ` ${className}` : ''}`}>
            <div className={`flex w-full items-center ${isManagement ? 'gap-2' : 'gap-3'}${actions ? ' justify-between' : ''}`}>
                <div className={`flex min-w-0 items-center ${isManagement ? 'gap-2' : 'gap-3'}`}>
                    {leading}
                    {shouldShowIcon ? (
                        <div className={`flex shrink-0 items-center justify-center bg-[var(--tag-icon-organization-bg)] p-2 text-[var(--tag-icon-organization-fg)] ${isManagement ? 'size-9 rounded-[8px]' : 'size-9 rounded-[8px]'} [&_svg]:size-5${iconClassName ? ` ${iconClassName}` : ''}`}>
                            {icon ?? <img src={iconSrc} alt={iconAlt} aria-hidden={decorative} className="size-6" />}
                        </div>
                    ) : null}
                    <span className={`${isManagement ? 'whitespace-nowrap text-[16px] font-semibold leading-6 text-[var(--color-text-text-primary,var(--app-text))]' : MANAGEMENT_PAGE_HEADER_TITLE_CLASS_NAME}${titleClassName ? ` ${titleClassName}` : ''}`}>{title}</span>
                    {titleAddon}
                </div>
                {actions ? <div className="flex shrink-0 items-center">{actions}</div> : null}
            </div>
            {children ? <div className="w-full">{children}</div> : null}
        </div>
    );
}

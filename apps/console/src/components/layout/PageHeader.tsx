import { createContext, useContext, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Button } from '@/components/ui/button';
import { IconButton } from '@/components/ui/icon-button';
import { IconArrowLeft } from '@/components/ui/icons';

// Keep the route's title and actions together in the stable application header.
export const PageHeaderTarget = createContext<HTMLElement | null>(null);
export function PageHeader({
    title,
    description,
    action,
    wrapActions = false,
    back,
    parent,
    meta,
}: {
    title: ReactNode;
    parent?: { label: string; onClick: () => void };
    description?: string;
    action?: ReactNode;
    wrapActions?: boolean;
    back?: { label: string; onClick: () => void; disabled?: boolean };
    meta?: ReactNode;
}) {
    const target = useContext(PageHeaderTarget);
    const heading = parent ? (
        <nav aria-label="面包屑" className="page-header-heading flex min-w-0 items-center gap-2">
            <Button variant="subtle" size="sm" onClick={parent.onClick} className="min-w-0 shrink text-muted-foreground">
                <span className="truncate">{parent.label}</span>
            </Button>
            <span aria-hidden="true" className="text-muted-foreground">/</span>
            <h1 aria-current="page" className="min-w-0 truncate text-section font-semibold">{title}</h1>
        </nav>
    ) : <div className="page-header-heading flex min-w-0 items-center gap-2">
        {back && <IconButton variant="subtle" label={back.label} onClick={back.onClick} disabled={back.disabled}><IconArrowLeft aria-hidden="true" /></IconButton>}
        <h1 className="min-w-0 truncate text-section font-semibold">{title}</h1>
        {meta && <div className="page-header-meta flex min-w-0 items-center self-center text-caption muted-text">{meta}</div>}
    </div>;
    if (target) {
        return <>
            {createPortal(<div className={`page-header-content ${wrapActions ? 'has-wrapped-actions' : ''}`}>
                {heading}
                {action && <div className="page-header-actions flex shrink-0 items-center gap-2">{action}</div>}
            </div>, target)}
            {description && <p className="muted-text mb-4 max-w-2xl text-body">{description}</p>}
        </>;
    }
    return (
        <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
            <div>
                {heading}
                {description && <p className="muted-text mt-2 max-w-2xl text-reading">
                    {description}
                </p>}
            </div>
            {action}
        </div>
    );
}

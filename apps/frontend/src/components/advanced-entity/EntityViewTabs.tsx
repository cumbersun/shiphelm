import { Tabs } from '@gate/gate-ui';
import type { EntityView } from './advancedEntityTypes';
import { ManagementTabs } from './ManagementTabs';

type EntityViewTabsProps = {
    views: EntityView[];
    activeViewId?: string;
    onChange: (viewId: string) => void;
    className?: string;
    variant?: 'legacy' | 'renewal';
    density?: 'default' | 'compact';
};

export function EntityViewTabs({
    views,
    activeViewId,
    onChange,
    className,
    variant = 'legacy',
    density = 'default',
}: EntityViewTabsProps) {
    if (variant === 'renewal') {
        const items = views.map((view) => ({ value: view.id, label: view.name }));
        if (density === 'compact') return <ManagementTabs items={items} value={activeViewId} onChange={onChange} className={className} />;
        return (
            <Tabs
                type="primary"
                size="lg"
                value={activeViewId ?? null}
                removeTabsPx
                removeAnimation
                className={className}
                classNames={{ list: 'gap-6', tab: '!px-0 !font-semibold' }}
                onChange={(viewId) => {
                    if (viewId) onChange(viewId);
                }}
            >
                <Tabs.List>
                    {views.map((view) => (
                        <Tabs.Tab key={view.id} value={view.id}>
                            {view.name}
                        </Tabs.Tab>
                    ))}
                </Tabs.List>
            </Tabs>
        );
    }

    return (
        <div className={['overflow-x-auto', className].filter(Boolean).join(' ')}>
            <div className="flex min-w-max items-center gap-1">
                {views.map((view) => (
                    <button
                        key={view.id}
                        type="button"
                        aria-pressed={activeViewId === view.id}
                        className={[
                            'rounded-md px-3 py-1.5 text-[13px] transition-colors',
                            activeViewId === view.id
                                ? 'bg-[var(--app-accent-soft)] font-medium text-[var(--app-accent)]'
                                : 'text-[var(--app-text-muted)] hover:bg-[var(--app-surface-alt)] hover:text-[var(--app-text)]',
                        ].join(' ')}
                        onClick={() => onChange(view.id)}
                    >
                        {view.name}
                    </button>
                ))}
            </div>
        </div>
    );
}

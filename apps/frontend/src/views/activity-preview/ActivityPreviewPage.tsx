import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';

/** Development-only fixture rendering the shared Moments timeline against a stable requirement. */
export function ActivityPreviewPage() {
    return (
        <main className="min-h-screen bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-6 py-10">
            <div className="mx-auto w-full max-w-[864px] rounded-xl border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))]">
                <ActivityTimelinePanel
                    objectId="12c755fc-0d65-45c1-bdd9-3e38866ba3f3"
                    objectType="requirement"
                />
            </div>
        </main>
    );
}

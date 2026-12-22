import type { QueryClient, QueryFilters } from '@tanstack/react-query';
import type { Requirement } from '@/types/requirementWorkflow';
import type { RequirementInfoReviewContent, RequirementInfoReviewDetail } from './requirementReviewApi';

// Called only after a successful save, using the values returned by the server.
export async function syncSavedRequirementContent(
    client: QueryClient,
    requirementId: string,
    content: Partial<RequirementInfoReviewContent>,
) {
    if (Object.keys(content).length === 0) return;
    const reviews: QueryFilters = {
        queryKey: ['requirement-info-review'],
        predicate: (query) => {
            const detail = query.state.data as RequirementInfoReviewDetail | undefined;
            if (detail && (detail.reviewStatus !== 'pending_confirm' || detail.taskStatus === 'completed')) return false;
            return query.meta?.requirementId === requirementId
                || detail?.currentRound?.requirementId === requirementId;
        },
    };
    // A GET started before the save must not replace these persisted values later.
    await Promise.all([
        client.cancelQueries({ queryKey: ['requirement', requirementId], exact: true }),
        client.cancelQueries(reviews),
    ]);
    client.setQueryData<Requirement>(['requirement', requirementId], (current) => (
        current ? { ...current, ...content } : current
    ));
    client.setQueriesData<RequirementInfoReviewDetail>(reviews, (current) => (
        current?.latestContent
            ? { ...current, latestContent: { ...current.latestContent, ...content } }
            : current
    ));
    // Mounted reviews revalidate in the background; inactive ones do so on entry.
    void client.invalidateQueries(reviews);
}

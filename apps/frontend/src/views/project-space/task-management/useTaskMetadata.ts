import { useMemo } from 'react';
import {
    getSelectableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { formatIterationOptionLabel, useIterationsQuery, type IterationType } from '@/api/iterationApi';

export function useTaskMetadata(spaceId: string, businessLineId: string) {
    const businessQuery = useBusinessTreeQuery(spaceId);
    const businessLines = useMemo(
        () => getSelectableBusinessTreeCascaderOptions(businessQuery.data?.list ?? []),
        [businessQuery.data?.list],
    );
    const selectedBusiness = useMemo(
        () => resolveBusinessLineOptionSelection(businessLines, businessLineId),
        [businessLineId, businessLines],
    );
    const iterationType = selectedBusiness?.iterationType === 'week' || selectedBusiness?.iterationType === 'biweek'
        ? selectedBusiness.iterationType as IterationType
        : undefined;
    const iterationEnabled = Boolean(iterationType);
    const iterationQuery = useIterationsQuery(
        iterationEnabled ? { iterationType } : undefined,
        { enabled: iterationEnabled },
    );
    const iterations = useMemo(
        () => (iterationQuery.data?.list ?? [])
            .slice()
            .sort((a, b) => String(a.startDate).localeCompare(String(b.startDate)))
            .map(iteration => ({
                value: iteration.id ?? `${iteration.iterationType}-${iteration.year}-${iteration.sequence}`,
                label: formatIterationOptionLabel(iteration),
                startDate: iteration.startDate,
                endDate: iteration.endDate,
            })),
        [iterationQuery.data?.list],
    );

    return {
        businessLines,
        businessLineLabel: selectedBusiness?.label ?? '',
        iterations,
        iterationEnabled,
        businessLoading: businessQuery.isLoading,
        iterationLoading: iterationQuery.isLoading,
        businessError: businessQuery.isError ? '业务线加载失败，请重试' : '',
        iterationError: iterationQuery.isError ? '迭代加载失败，请重试' : '',
        retryBusiness: () => { void businessQuery.refetch(); },
        retryIterations: () => { void iterationQuery.refetch(); },
    };
}

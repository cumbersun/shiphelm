import { deliveryOutlierParams, type DeliveryOutlierConfig } from '@/views/metrics/metricsOutlierRules';
import type { SkillCoverageMetrics } from '@/views/metrics/metricsSkillCoverage';
import { useQuery, type UseQueryOptions } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

export const metricsRequestTimeout = 120_000;

// 「数据与度量」聚合指标，对接后端 GET /api/metrics/overview。
// 响应结构与 apps/backend/internal/handler/metrics_handler.go 的 metricsOverviewResp 对齐。

export interface MetricsFilter extends Partial<DeliveryOutlierConfig> {
    projectId?: string;
    businessId?: string;
    spaceId?: string;
    /** 默认 completed；all 表示全部需求 */
    requirementStatus?: 'completed' | 'all' | string;
    /** 默认 true；按交付周期上下限及阶段等待上限排除异常样本。 */
    excludeDeliveryOutliers?: boolean;
    /** RFC3339 或 YYYY-MM-DD；completed 范围作用于 completed_at，all 范围作用于 created_at */
    from?: string;
    to?: string;
}

export interface DeliveryCycleMetric {
    count: number;
    avgSeconds: number;
    avgDays: number;
    p10Days?: number;
    p20Days?: number;
    p30Days?: number;
    p40Days?: number;
    p50Seconds: number;
    p50Days: number;
    p60Days?: number;
    p70Days?: number;
    p80Seconds: number;
    p90Seconds?: number;
    p80Days: number;
    p90Days?: number;
}

export interface DeliveryCycleSegmentMetric extends DeliveryCycleMetric {
    segment: 'complex' | 'simple' | string;
    label: string;
}

export interface MeegleBucketCount {
    label: string;
    count: number;
}

export interface MeegleTypeDist {
    segment: string;
    count: number;
    avg_days: number;
    median_days: number;
    p90_days: number;
    buckets: MeegleBucketCount[];
}

export interface MeeglePeriodPoint {
    period: string;
    segment: string;
    count: number;
    median_days: number;
    avg_days: number;
}

export interface MeegleBaselineResponse {
    configured: boolean;
    period: 'month' | 'quarter' | 'year' | string;
    bucket_keys: string[];
    items: MeegleTypeDist[];
    role_items: MeegleTypeDist[];
    trend: MeeglePeriodPoint[];
    total: number;
}

export interface DeliveryCycleDetailItem {
    /** Codrive 交付周期实际起点；Meegle 无此字段。 */
    delivery_started_at?: string;
    requirement_id?: string;
    story_id: string;
    story_key?: string;
    story_name?: string;
    story_url?: string;
    project_name?: string;
    business_name?: string;
    iteration?: string;
    all_work_days?: number | null;
    development_role_count?: number;
    development_roles?: string;
    segment: string;
    delivery_days?: number | null;
    create_at?: string;
    finish_time?: string;
    source?: string;
    reason_code?: string;
    reason?: string;
    status?: string;
    node_code?: string;
    node_title?: string;
    dwell_days?: number | null;
    execution_days?: number | null;
    waiting_days?: number | null;
    previous_node_completed_at?: string;
    node_started_at?: string;
    node_completed_at?: string;
}

export type MeegleBaselineDetailItem = DeliveryCycleDetailItem;

export interface DeliveryCycleDetailsResponse {
    configured: boolean;
    source: 'codrive' | string;
    segment: string;
    total: number;
    limit?: number;
    offset?: number;
    hasMore?: boolean;
    items: DeliveryCycleDetailItem[];
}

export interface MeegleBaselineDetailsResponse {
    configured: boolean;
    segment: string;
    total: number;
    items: MeegleBaselineDetailItem[];
}

export interface NodeDwellMetric {
    nodeCode: string;
    title: string;
    scopeCount: number;
    count: number;
    excludedCount: number;
    avgSeconds: number;
    avgHours: number;
    avgExecutionSeconds: number;
    avgExecutionHours: number;
    avgWaitingSeconds: number;
    avgWaitingHours: number;
    p50Seconds: number;
    p50Hours: number;
    p90Seconds: number;
    p90Hours: number;
}

export type NodeDwellDetailScope = 'all' | 'included' | 'excluded';
export type NodeDwellMetricMode = 'latest' | 'legacy';

export interface AgentTaskSuccessMetric {
    total: number;
    success: number;
    failed: number;
    cancelled: number;
    running: number;
    pending: number;
    other: number;
    finished: number;
    successRate: number;
    successRateFinished: number;
}

export interface AgentCoverageMetric {
    totalRequirements: number;
    coveredRequirements: number;
    coverageRate: number;
}

export interface AgentArtifactAdoptionMetric {
    total: number;
    adopted: number;
    adoptionRate: number;
}

export interface RequirementSummaryMetric {
    total: number;
    completed: number;
}

export type PlatformUsageFilter = Pick<MetricsFilter, 'projectId' | 'businessId' | 'spaceId' | 'from' | 'to'>;
export type RequirementThroughputMetricType = 'created' | 'completed';

export interface RequirementThroughputMetric {
    created: number;
    completed: number;
}

export interface BusinessThroughputMetric extends RequirementThroughputMetric {
    businessId: string;
    businessName: string;
    parentBusinessId?: string;
}

export interface PlatformUsageResponse {
    filter: MetricsFilter;
    activeUsers: number;
    activityAvailable: boolean;
    activityNote: string;
    total: RequirementThroughputMetric;
    byParentBusiness: BusinessThroughputMetric[];
    byBusiness: BusinessThroughputMetric[];
}

export interface QualityReviewDurationMetric {
    /** false 表示无法从质量审查明细源识别并排除自动通过样本。 */
    available?: boolean;
    count: number;
    avgSeconds: number;
    avgHours: number;
    p50Seconds: number;
    p50Hours: number;
    p95Seconds: number;
    p95Hours: number;
}

export interface QualitySuggestionAdoptionMetric {
    total: number;
    valid: number;
    adopted: number;
    adoptionRate: number;
}

export interface QualityCheckItemDistributionMetric {
    type: string;
    label: string;
    count: number;
    rate: number;
}

export interface QualityReviewMetrics {
    /** false 表示质量审查明细数据源未连接；缺省用于兼容旧版后端。 */
    aiMetricsAvailable?: boolean;
    reviewDuration: QualityReviewDurationMetric;
    suggestionAdoption: QualitySuggestionAdoptionMetric;
    checkItemDistribution: QualityCheckItemDistributionMetric[];
}

export type QualityReviewDrilldownMetric = 'duration' | 'suggestion' | 'check_item';

export interface QualityReviewDetailItem {
    requirementId: string;
    requirementNo: string;
    requirementTitle: string;
    requirementUrl: string;
    reviewWorkItemId?: string;
    unitId?: string;
    roundId?: string;
    roundNo?: number;
    findingId?: string;
    findingTitle?: string;
    suggestion?: string;
    itemType?: string;
    itemLabel?: string;
    severity?: string;
    status?: string;
    action?: string;
    resolutionReason?: string;
    valid: boolean;
    adopted: boolean;
    exclusionReason?: string;
    startedAt?: string;
    completedAt?: string;
    roundCreatedAt?: string;
    durationSeconds?: number;
    durationHours?: number;
}

export interface QualityReviewDetailsResponse {
    available: boolean;
    metric: QualityReviewDrilldownMetric;
    itemType?: string;
    total: number;
    limit: number;
    offset: number;
    hasMore: boolean;
    items: QualityReviewDetailItem[];
}

export interface MetricsOverviewResponse {
    filter: MetricsFilter;
    requirementSummary: RequirementSummaryMetric;
    deliveryCycle: DeliveryCycleMetric;
    deliveryCycleSegments: DeliveryCycleSegmentMetric[];
    deliveryCycleRoleSegments?: DeliveryCycleSegmentMetric[];
    deliveryCyclePrioritySegments?: DeliveryCycleSegmentMetric[];
    deliveryCycleFormSegments?: DeliveryCycleSegmentMetric[];
    skillCoverage?: SkillCoverageMetrics;
    waitingTrend?: { period: string; bucket: string; nodeCode: string; count: number; avgWaitingDays: number }[];
    deliveryCycleTrend?: { period: string; bucket: string; count: number; avgDays: number; p10Days: number; p20Days: number; p30Days: number; p40Days: number; p50Days: number; p60Days: number; p70Days: number; p80Days: number; p90Days: number }[];
    deliveryCycleComplexitySegments?: DeliveryCycleSegmentMetric[];
    nodeDwell: NodeDwellMetric[];
    nodeDwellLegacy: NodeDwellMetric[];
    agentTaskSuccess: AgentTaskSuccessMetric;
    agentCoverage: AgentCoverageMetric;
    agentArtifactAdoption: AgentArtifactAdoptionMetric;
    qualityReview?: QualityReviewMetrics;
}

export interface BusinessDeliveryMetric {
    businessId: string;
    businessName: string;
    level: 'parent' | 'child' | string;
    parentBusinessId?: string;
    total: number;
    completed: number;
    sampleCount: number;
    excludedCount: number;
    avgDeliveryDays?: number | null;
    avgDeliveryHours?: number | null;
    children?: BusinessDeliveryMetric[];
}

export interface BusinessDeliveryResponse {
    filter: MetricsFilter;
    items: BusinessDeliveryMetric[];
}

export interface MetricsDiagnosisRequest {
    filter: MetricsFilter;
    overview: MetricsOverviewResponse;
    meegleBaseline?: MeegleBaselineResponse;
    extra?: Record<string, unknown>;
}

export interface MetricsDiagnosisResponse {
    configured: boolean;
    analysis: string;
    model?: string;
    generatedAt?: string;
}

export function metricsOverviewQueryKey(filter?: MetricsFilter) {
    return ['metrics-overview', filter ?? {}] as const;
}

export async function fetchMetricsOverview(filter?: MetricsFilter): Promise<MetricsOverviewResponse> {
    const sp = new URLSearchParams();
    if (filter?.projectId) sp.set('projectId', filter.projectId);
    if (filter?.businessId) sp.set('businessId', filter.businessId);
    if (filter?.spaceId) sp.set('spaceId', filter.spaceId);
    if (filter?.requirementStatus) sp.set('requirementStatus', filter.requirementStatus);
    if (typeof filter?.excludeDeliveryOutliers === 'boolean') sp.set('excludeDeliveryOutliers', String(filter.excludeDeliveryOutliers));
    for (const [key, value] of Object.entries(deliveryOutlierParams(filter))) sp.set(key, String(value));
    if (filter?.from) sp.set('from', filter.from);
    if (filter?.to) sp.set('to', filter.to);
    const qs = sp.toString();
    const { data } = await request.get<MetricsOverviewResponse>(
        qs ? `/api/metrics/overview?${qs}` : '/api/metrics/overview',
        { timeout: metricsRequestTimeout },
    );
    return data;
}

export function metricsOverviewSummaryQueryKey(filter?: MetricsFilter) {
    return ['metrics-overview-summary', filter ?? {}] as const;
}

export async function fetchMetricsOverviewSummary(filter?: MetricsFilter): Promise<MetricsOverviewResponse> {
    const sp = new URLSearchParams();
    if (filter?.projectId) sp.set('projectId', filter.projectId);
    if (filter?.businessId) sp.set('businessId', filter.businessId);
    if (filter?.spaceId) sp.set('spaceId', filter.spaceId);
    if (filter?.requirementStatus) sp.set('requirementStatus', filter.requirementStatus);
    if (typeof filter?.excludeDeliveryOutliers === 'boolean') sp.set('excludeDeliveryOutliers', String(filter.excludeDeliveryOutliers));
    for (const [key, value] of Object.entries(deliveryOutlierParams(filter))) sp.set(key, String(value));
    if (filter?.from) sp.set('from', filter.from);
    if (filter?.to) sp.set('to', filter.to);
    const qs = sp.toString();
    const { data } = await request.get<MetricsOverviewResponse>(
        qs ? `/api/metrics/overview/summary?${qs}` : '/api/metrics/overview/summary',
        { timeout: metricsRequestTimeout },
    );
    return data;
}

export function useMetricsOverviewSummaryQuery(
    filter?: MetricsFilter,
    options?: Omit<UseQueryOptions<MetricsOverviewResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: metricsOverviewSummaryQueryKey(filter),
        queryFn: () => fetchMetricsOverviewSummary(filter),
        staleTime: 60_000,
        ...options,
    });
}

export function useMetricsOverviewQuery(
    filter?: MetricsFilter,
    options?: Omit<UseQueryOptions<MetricsOverviewResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: metricsOverviewQueryKey(filter),
        queryFn: () => fetchMetricsOverview(filter),
        staleTime: 60_000,
        ...options,
    });
}

export function platformUsageQueryKey(filter?: PlatformUsageFilter) {
    return ['metrics-platform-usage', filter?.projectId ?? '', filter?.businessId ?? '', filter?.spaceId ?? '', filter?.from ?? '', filter?.to ?? ''] as const;
}

export async function fetchPlatformUsage(filter?: PlatformUsageFilter): Promise<PlatformUsageResponse> {
    const sp = new URLSearchParams();
    if (filter?.projectId) sp.set('projectId', filter.projectId);
    if (filter?.businessId) sp.set('businessId', filter.businessId);
    if (filter?.spaceId) sp.set('spaceId', filter.spaceId);
    if (filter?.from) sp.set('from', filter.from);
    if (filter?.to) sp.set('to', filter.to);
    const qs = sp.toString();
    const { data } = await request.get<PlatformUsageResponse>(
        qs ? `/api/metrics/platform-usage?${qs}` : '/api/metrics/platform-usage',
        { timeout: metricsRequestTimeout },
    );
    return data;
}

export function usePlatformUsageQuery(
    filter?: PlatformUsageFilter,
    options?: Omit<UseQueryOptions<PlatformUsageResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: platformUsageQueryKey(filter),
        queryFn: () => fetchPlatformUsage(filter),
        staleTime: 60_000,
        ...options,
    });
}

export function platformUsageDetailsQueryKey(metric: RequirementThroughputMetricType, filter?: PlatformUsageFilter, page?: MetricsDetailsPage) {
    return ['metrics-platform-usage-details', metric, ...platformUsageQueryKey(filter).slice(1), page?.limit ?? 200, page?.offset ?? 0] as const;
}

export async function fetchPlatformUsageDetails(
    metric: RequirementThroughputMetricType,
    filter?: PlatformUsageFilter,
    page?: MetricsDetailsPage,
): Promise<DeliveryCycleDetailsResponse> {
    const { data } = await request.get<DeliveryCycleDetailsResponse>('/api/metrics/platform-usage/details', {
        timeout: metricsRequestTimeout,
        params: {
            metric,
            ...(filter?.projectId ? { projectId: filter.projectId } : {}),
            ...(filter?.businessId ? { businessId: filter.businessId } : {}),
            ...(filter?.spaceId ? { spaceId: filter.spaceId } : {}),
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(page ? { limit: page.limit, offset: page.offset } : {}),
        },
    });
    return data;
}

export function usePlatformUsageDetailsQuery(
    metric: RequirementThroughputMetricType,
    filter?: PlatformUsageFilter,
    options?: Omit<UseQueryOptions<DeliveryCycleDetailsResponse>, 'queryKey' | 'queryFn'>,
    page?: MetricsDetailsPage,
) {
    return useQuery({
        queryKey: platformUsageDetailsQueryKey(metric, filter, page),
        queryFn: () => fetchPlatformUsageDetails(metric, filter, page),
        staleTime: 60_000,
        ...options,
    });
}

export function businessDeliveryQueryKey(filter?: MetricsFilter) {
    return ['metrics-business-delivery', filter ?? {}] as const;
}

export async function fetchBusinessDelivery(filter?: MetricsFilter): Promise<BusinessDeliveryResponse> {
    const sp = new URLSearchParams();
    if (filter?.projectId) sp.set('projectId', filter.projectId);
    if (filter?.businessId) sp.set('businessId', filter.businessId);
    if (filter?.spaceId) sp.set('spaceId', filter.spaceId);
    if (filter?.requirementStatus) sp.set('requirementStatus', filter.requirementStatus);
    if (typeof filter?.excludeDeliveryOutliers === 'boolean') sp.set('excludeDeliveryOutliers', String(filter.excludeDeliveryOutliers));
    for (const [key, value] of Object.entries(deliveryOutlierParams(filter))) sp.set(key, String(value));
    if (filter?.from) sp.set('from', filter.from);
    if (filter?.to) sp.set('to', filter.to);
    const qs = sp.toString();
    const { data } = await request.get<BusinessDeliveryResponse>(
        qs ? `/api/metrics/business-delivery?${qs}` : '/api/metrics/business-delivery',
        { timeout: metricsRequestTimeout },
    );
    return data;
}

export function useBusinessDeliveryQuery(
    filter?: MetricsFilter,
    options?: Omit<UseQueryOptions<BusinessDeliveryResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: businessDeliveryQueryKey(filter),
        queryFn: () => fetchBusinessDelivery(filter),
        staleTime: 60_000,
        ...options,
    });
}

export type BusinessDeliveryDetailScope = 'all' | 'completed';

export async function fetchBusinessDeliveryDetails(
    scope: BusinessDeliveryDetailScope,
    filter: Pick<MetricsFilter, 'spaceId' | 'businessId'>,
    page?: MetricsDetailsPage,
): Promise<DeliveryCycleDetailsResponse> {
    const { data } = await request.get<DeliveryCycleDetailsResponse>('/api/metrics/business-delivery/details', {
        params: {
            scope,
            ...(filter.spaceId ? { spaceId: filter.spaceId } : {}),
            ...(filter.businessId ? { businessId: filter.businessId } : {}),
            ...(page ? { limit: page.limit, offset: page.offset } : {}),
        },
    });
    return data;
}

export function useBusinessDeliveryDetailsQuery(
    scope: BusinessDeliveryDetailScope,
    filter: Pick<MetricsFilter, 'spaceId' | 'businessId'>,
    options?: Omit<UseQueryOptions<DeliveryCycleDetailsResponse>, 'queryKey' | 'queryFn'>,
    page?: MetricsDetailsPage,
) {
    return useQuery({
        queryKey: ['metrics-business-delivery-details', scope, filter.spaceId ?? '', filter.businessId ?? '', page ?? {}],
        queryFn: () => fetchBusinessDeliveryDetails(scope, filter, page),
        staleTime: 5 * 60_000,
        ...options,
    });
}

export function meegleBaselineQueryKey(period: string, filter?: Pick<MetricsFilter, 'from' | 'to' | 'excludeDeliveryOutliers'>) {
    return ['metrics-meegle-baseline', period, filter?.from ?? '', filter?.to ?? '', filter?.excludeDeliveryOutliers ?? true] as const;
}

export async function fetchMeegleBaseline(
    period = 'month',
    filter?: Pick<MetricsFilter, 'from' | 'to' | 'excludeDeliveryOutliers'>,
): Promise<MeegleBaselineResponse> {
    const { data } = await request.get<MeegleBaselineResponse>('/api/metrics/meegle-baseline', {
        params: {
            period,
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(typeof filter?.excludeDeliveryOutliers === 'boolean' ? { excludeDeliveryOutliers: String(filter.excludeDeliveryOutliers) } : {}),
        },
    });
    return data;
}

export function useMeegleBaselineQuery(
    period = 'month',
    filter?: Pick<MetricsFilter, 'from' | 'to' | 'excludeDeliveryOutliers'>,
    options?: Omit<UseQueryOptions<MeegleBaselineResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: meegleBaselineQueryKey(period, filter),
        queryFn: () => fetchMeegleBaseline(period, filter),
        staleTime: 10 * 60_000,
        ...options,
    });
}

export function meegleBaselineDetailsQueryKey(segment: string, filter?: Pick<MetricsFilter, 'from' | 'to' | 'excludeDeliveryOutliers'>) {
    return ['metrics-meegle-baseline-details', segment, filter?.from ?? '', filter?.to ?? '', filter?.excludeDeliveryOutliers ?? true] as const;
}

export async function fetchMeegleBaselineDetails(
    segment: string,
    filter?: Pick<MetricsFilter, 'from' | 'to' | 'excludeDeliveryOutliers'>,
    limit = 50,
): Promise<MeegleBaselineDetailsResponse> {
    const { data } = await request.get<MeegleBaselineDetailsResponse>('/api/metrics/meegle-baseline/details', {
        params: {
            segment,
            limit,
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(typeof filter?.excludeDeliveryOutliers === 'boolean' ? { excludeDeliveryOutliers: String(filter.excludeDeliveryOutliers) } : {}),
        },
    });
    return data;
}

export function useMeegleBaselineDetailsQuery(
    segment: string,
    filter?: Pick<MetricsFilter, 'from' | 'to' | 'excludeDeliveryOutliers'>,
    options?: Omit<UseQueryOptions<MeegleBaselineDetailsResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: meegleBaselineDetailsQueryKey(segment, filter),
        queryFn: () => fetchMeegleBaselineDetails(segment, filter),
        staleTime: 5 * 60_000,
        ...options,
    });
}

export interface MetricsDetailsPage {
    limit: number;
    offset: number;
}

export function qualityReviewDetailsQueryKey(
    metric: QualityReviewDrilldownMetric,
    itemType: string | undefined,
    filter?: Pick<MetricsFilter, 'projectId' | 'spaceId' | 'businessId' | 'from' | 'to'>,
    page?: MetricsDetailsPage,
) {
    return ['metrics-quality-review-details', metric, itemType ?? '', filter ?? {}, page ?? {}] as const;
}

export async function fetchQualityReviewDetails(
    metric: QualityReviewDrilldownMetric,
    itemType: string | undefined,
    filter?: Pick<MetricsFilter, 'projectId' | 'spaceId' | 'businessId' | 'from' | 'to'>,
    page?: MetricsDetailsPage,
): Promise<QualityReviewDetailsResponse> {
    const { data } = await request.get<QualityReviewDetailsResponse>('/api/metrics/quality-review/details', {
        params: {
            metric,
            ...(itemType ? { itemType } : {}),
            ...(filter?.projectId ? { projectId: filter.projectId } : {}),
            ...(filter?.spaceId ? { spaceId: filter.spaceId } : {}),
            ...(filter?.businessId ? { businessId: filter.businessId } : {}),
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(page ? { limit: page.limit, offset: page.offset } : {}),
        },
    });
    return data;
}

export async function fetchAllQualityReviewDetails(
    metric: QualityReviewDrilldownMetric,
    itemType: string | undefined,
    filter?: Pick<MetricsFilter, 'projectId' | 'spaceId' | 'businessId' | 'from' | 'to'>,
): Promise<QualityReviewDetailItem[]> {
    const items: QualityReviewDetailItem[] = [];
    const limit = 500;
    let offset = 0;
    while (true) {
        const page = await fetchQualityReviewDetails(metric, itemType, filter, { limit, offset });
        if (!page.available) throw new Error('质量审查明细数据源未连接');
        items.push(...page.items);
        if (!page.hasMore) return items;
        if (page.items.length === 0) throw new Error('质量审查明细分页异常');
        offset += page.items.length;
    }
}

export function useQualityReviewDetailsQuery(
    metric: QualityReviewDrilldownMetric,
    itemType: string | undefined,
    filter?: Pick<MetricsFilter, 'projectId' | 'spaceId' | 'businessId' | 'from' | 'to'>,
    options?: Omit<UseQueryOptions<QualityReviewDetailsResponse>, 'queryKey' | 'queryFn'>,
    page?: MetricsDetailsPage,
) {
    return useQuery({
        queryKey: qualityReviewDetailsQueryKey(metric, itemType, filter, page),
        queryFn: () => fetchQualityReviewDetails(metric, itemType, filter, page),
        staleTime: 60_000,
        ...options,
    });
}

export type DeliveryDetailsFilter = Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'> & { trendPeriod?: 'month' | 'week'; trendBucket?: string };

export function deliveryCycleDetailsQueryKey(segment: string, filter?: DeliveryDetailsFilter, page?: MetricsDetailsPage) {
    return ['metrics-delivery-cycle-details', segment, filter?.trendPeriod ?? '', filter?.trendBucket ?? '', filter?.spaceId ?? '', filter?.businessId ?? '', filter?.requirementStatus ?? '', filter?.excludeDeliveryOutliers ?? '', filter?.deliveryCycleMinDays ?? '', filter?.deliveryCycleMaxDays ?? '', filter?.deliveryStageWaitMaxDays ?? '', filter?.from ?? '', filter?.to ?? '', page?.limit ?? 200, page?.offset ?? 0] as const;
}

export async function fetchDeliveryCycleDetails(
    segment: string,
    filter?: DeliveryDetailsFilter,
    page?: MetricsDetailsPage,
): Promise<DeliveryCycleDetailsResponse> {
    const { data } = await request.get<DeliveryCycleDetailsResponse>('/api/metrics/delivery-cycle/details', {
        params: {
            segment,
            trendPeriod: filter?.trendPeriod,
            trendBucket: filter?.trendBucket,
            ...(filter?.spaceId ? { spaceId: filter.spaceId } : {}),
            ...(filter?.businessId ? { businessId: filter.businessId } : {}),
            ...(filter?.requirementStatus ? { requirementStatus: filter.requirementStatus } : {}),
            ...(typeof filter?.excludeDeliveryOutliers === 'boolean' ? { excludeDeliveryOutliers: String(filter.excludeDeliveryOutliers) } : {}),
            ...deliveryOutlierParams(filter),
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(page ? { limit: page.limit, offset: page.offset } : {}),
        },
    });
    return data;
}

export function useDeliveryCycleDetailsQuery(
    segment: string,
    filter?: DeliveryDetailsFilter,
    options?: Omit<UseQueryOptions<DeliveryCycleDetailsResponse>, 'queryKey' | 'queryFn'>,
    page?: MetricsDetailsPage,
) {
    return useQuery({
        queryKey: deliveryCycleDetailsQueryKey(segment, filter, page),
        queryFn: () => fetchDeliveryCycleDetails(segment, filter, page),
        staleTime: 5 * 60_000,
        ...options,
    });
}

export function nodeDwellDetailsQueryKey(
    nodeCode: string,
    scope: NodeDwellDetailScope,
    mode: NodeDwellMetricMode,
    filter?: Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'>,
    page?: MetricsDetailsPage,
) {
    return ['metrics-node-dwell-details', nodeCode, scope, mode, filter?.spaceId ?? '', filter?.businessId ?? '', filter?.requirementStatus ?? '', filter?.excludeDeliveryOutliers ?? '', filter?.deliveryCycleMinDays ?? '', filter?.deliveryCycleMaxDays ?? '', filter?.deliveryStageWaitMaxDays ?? '', filter?.from ?? '', filter?.to ?? '', page?.limit ?? 200, page?.offset ?? 0] as const;
}

export async function fetchNodeDwellDetails(
    nodeCode: string,
    scope: NodeDwellDetailScope,
    mode: NodeDwellMetricMode,
    filter?: Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'>,
    page?: MetricsDetailsPage,
): Promise<DeliveryCycleDetailsResponse> {
    const { data } = await request.get<DeliveryCycleDetailsResponse>('/api/metrics/node-dwell/details', {
        params: {
            nodeCode,
            scope,
            mode,
            ...(filter?.spaceId ? { spaceId: filter.spaceId } : {}),
            ...(filter?.businessId ? { businessId: filter.businessId } : {}),
            ...(filter?.requirementStatus ? { requirementStatus: filter.requirementStatus } : {}),
            ...(typeof filter?.excludeDeliveryOutliers === 'boolean' ? { excludeDeliveryOutliers: String(filter.excludeDeliveryOutliers) } : {}),
            ...deliveryOutlierParams(filter),
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(page ? { limit: page.limit, offset: page.offset } : {}),
        },
    });
    return data;
}

export function useNodeDwellDetailsQuery(
    nodeCode: string,
    scope: NodeDwellDetailScope,
    mode: NodeDwellMetricMode,
    filter?: Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'>,
    options?: Omit<UseQueryOptions<DeliveryCycleDetailsResponse>, 'queryKey' | 'queryFn'>,
    page?: MetricsDetailsPage,
) {
    return useQuery({
        queryKey: nodeDwellDetailsQueryKey(nodeCode, scope, mode, filter, page),
        queryFn: () => fetchNodeDwellDetails(nodeCode, scope, mode, filter, page),
        staleTime: 5 * 60_000,
        ...options,
    });
}

export function deliveryCycleExclusionsQueryKey(filter?: Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'>, page?: MetricsDetailsPage) {
    return ['metrics-delivery-cycle-exclusions', filter?.spaceId ?? '', filter?.businessId ?? '', filter?.requirementStatus ?? '', filter?.excludeDeliveryOutliers ?? '', filter?.deliveryCycleMinDays ?? '', filter?.deliveryCycleMaxDays ?? '', filter?.deliveryStageWaitMaxDays ?? '', filter?.from ?? '', filter?.to ?? '', page?.limit ?? 200, page?.offset ?? 0] as const;
}

export async function fetchDeliveryCycleExclusions(
    filter?: Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'>,
    page?: MetricsDetailsPage,
): Promise<DeliveryCycleDetailsResponse> {
    const { data } = await request.get<DeliveryCycleDetailsResponse>('/api/metrics/delivery-cycle/exclusions', {
        params: {
            ...(filter?.spaceId ? { spaceId: filter.spaceId } : {}),
            ...(filter?.businessId ? { businessId: filter.businessId } : {}),
            ...(filter?.requirementStatus ? { requirementStatus: filter.requirementStatus } : {}),
            ...(typeof filter?.excludeDeliveryOutliers === 'boolean' ? { excludeDeliveryOutliers: String(filter.excludeDeliveryOutliers) } : {}),
            ...deliveryOutlierParams(filter),
            ...(filter?.from ? { from: filter.from } : {}),
            ...(filter?.to ? { to: filter.to } : {}),
            ...(page ? { limit: page.limit, offset: page.offset } : {}),
        },
    });
    return data;
}

export function useDeliveryCycleExclusionsQuery(
    filter?: Pick<MetricsFilter, 'spaceId' | 'businessId' | 'requirementStatus' | 'excludeDeliveryOutliers' | keyof DeliveryOutlierConfig | 'from' | 'to'>,
    options?: Omit<UseQueryOptions<DeliveryCycleDetailsResponse>, 'queryKey' | 'queryFn'>,
    page?: MetricsDetailsPage,
) {
    return useQuery({
        queryKey: deliveryCycleExclusionsQueryKey(filter, page),
        queryFn: () => fetchDeliveryCycleExclusions(filter, page),
        staleTime: 5 * 60_000,
        ...options,
    });
}

export async function fetchMetricsDiagnosis(payload: MetricsDiagnosisRequest): Promise<MetricsDiagnosisResponse> {
    const { data } = await request.post<MetricsDiagnosisResponse>('/api/metrics/diagnosis', payload, { timeout: 120_000 });
    return data;
}

type MetricsDiagnosisStreamEvent = {
    type: 'connected' | 'ping' | 'delta' | 'done' | 'error';
    configured?: boolean;
    text?: string;
    message?: string;
    model?: string;
    generatedAt?: string;
};

export async function streamMetricsDiagnosis(
    payload: MetricsDiagnosisRequest,
    onUpdate: (response: MetricsDiagnosisResponse) => void,
): Promise<MetricsDiagnosisResponse> {
    const base = import.meta.env.VITE_API_BASE_URL ?? '';
    const userId = useCurrentUserStore.getState().user?.userId;
    const headers: Record<string, string> = {
        Accept: 'text/event-stream',
        'Content-Type': 'application/json',
    };
    if (userId) headers['X-User-Id'] = userId;

    const response = await fetch(`${base}/api/metrics/diagnosis/stream`, {
        method: 'POST',
        headers,
        credentials: 'include',
        body: JSON.stringify(payload),
    });
    if (!response.ok || !response.body) {
        const message = await response.text();
        throw new Error(message || `AI 诊断请求失败（${response.status}）`);
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    let analysis = '';
    let configured = true;
    let model: string | undefined;
    let generatedAt: string | undefined;
    let completed = false;

    const consumeFrame = (frame: string) => {
        const data = frame
            .split('\n')
            .filter((line) => line.startsWith('data:'))
            .map((line) => line.slice(5).trim())
            .join('\n');
        if (!data) return;
        const event = JSON.parse(data) as MetricsDiagnosisStreamEvent;
        if (event.type === 'connected') {
            configured = event.configured ?? true;
            model = event.model;
        } else if (event.type === 'delta') {
            analysis += event.text ?? '';
            onUpdate({ configured, analysis, model });
        } else if (event.type === 'done') {
            completed = true;
            model = event.model ?? model;
            generatedAt = event.generatedAt;
        } else if (event.type === 'error') {
            throw new Error(event.message || 'AI 诊断失败');
        }
    };

    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
        let boundary: number;
        while ((boundary = buffer.indexOf('\n\n')) >= 0) {
            const frame = buffer.slice(0, boundary);
            buffer = buffer.slice(boundary + 2);
            consumeFrame(frame);
        }
    }
    if (!completed) throw new Error('AI 诊断连接意外中断');
    const result = { configured, analysis, model, generatedAt };
    onUpdate(result);
    return result;
}

export async function fetchSkillCoverageDetails(filter: MetricsFilter, scope: import('@/views/metrics/skillCoverageDetails').CoverageScope, page: MetricsDetailsPage) {
    const { data } = await request.get<{ items: import('@/views/metrics/skillCoverageDetails').SkillCoverageDetail[]; total: number; hasMore: boolean }>('/api/metrics/skill-coverage/details', {
        params: { ...filter, scope, ...page },
    });
    return data;
}

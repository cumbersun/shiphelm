export type ReleaseDashboardStatus = 'COMPLETED' | 'PENDING' | 'OVERDUE';

export type ReleaseDashboardAnomalyReason =
    | 'RELEASED_DATE_MISSING';

export interface ReleaseDashboardFilters {
    clientType?: 'APP' | 'WEB' | 'H5' | 'BE';
    spaceIds: string[];
    businessIds: string[];
    keyword?: string;
}

export interface ReleaseDashboardRequirement {
    id: string;
    requirementNo: string;
    title: string;
    releasedDate: string;
    plannedReleaseAt?: number;
    priority: string;
    status: ReleaseDashboardStatus;
    clientTypes: string[];
    business?: { id: string; name: string };
    productManagers: Array<{ userId: string; username: string; avatarUrl?: string }>;
}

export interface ReleaseDashboardPagination {
    page: number;
    pageSize: number;
    totalItems: number;
    totalPages: number;
}

export interface ReleaseDashboardRequirementPage {
    list: ReleaseDashboardRequirement[];
    pagination: ReleaseDashboardPagination;
}

export interface ReleaseDashboardResponse {
    generatedAt: number;
    timezone: string;
    window: {
        today: string;
        startDate: string;
        endDate: string;
        weeks: Array<{ key: 'CURRENT' | 'NEXT'; label: string; startDate: string; endDate: string }>;
    };
    metrics: {
        todayPlannedCount: number;
        todayCompletedCount: number;
        todayCompletionRatio: number;
        todayPlatformCounts: Array<{ clientType: string; count: number }>;
        windowReleaseCount: number;
        windowBusinessCount: number;
    };
    today: ReleaseDashboardRequirementPage;
    calendar: Array<{
        key: 'CURRENT' | 'NEXT';
        label: string;
        startDate: string;
        endDate: string;
        days: Array<{ date: string; weekday: number; total: number; preview: ReleaseDashboardRequirement[] }>;
    }>;
    businessDistribution: Array<{ businessId: string; businessName: string; count: number }>;
    clientTypeDistribution: {
        totalMemberships: number;
        items: Array<{ clientType: string; count: number; ratio: number }>;
    };
    anomalySummary: {
        total: number;
        reasonCounts: Array<{ reason: ReleaseDashboardAnomalyReason; count: number }>;
    };
    spaceOptions: Array<{
        id: string;
        name: string;
        businessOptions?: Array<{ id: string; name: string; children?: Array<{ id: string; name: string }> }>;
    }>;
    businessOptions: Array<{ id: string; name: string; children?: Array<{ id: string; name: string }> }>;
}

export interface ReleaseDashboardAnomalyRequirement extends ReleaseDashboardRequirement {
    reasons: ReleaseDashboardAnomalyReason[];
    templateName?: string;
    templateVersion?: number;
}

export interface ReleaseDashboardAnomalyPage {
    list: ReleaseDashboardAnomalyRequirement[];
    pagination: ReleaseDashboardPagination;
}

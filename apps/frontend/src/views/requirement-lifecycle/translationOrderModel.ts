export interface TransflowIntegrationReadiness {
    apiReady: boolean;
    createReady: boolean;
}

export const DEFAULT_TRANSFLOW_CREATE_PAGE_URL = '';

export function resolveTransflowRequirementUrl(requirementUrl: string): string {
    return new URL(requirementUrl).toString();
}

export function resolveTransflowIntegrationReadiness({
    createPageUrl,
    sourceCode,
}: {
    createPageUrl?: string;
    sourceCode?: string;
}): TransflowIntegrationReadiness {
    return {
        apiReady: true,
        createReady: isSafeExternalHttpUrl(createPageUrl?.trim() || '') && Boolean(sourceCode?.trim()),
    };
}

export function buildTransflowCreateUrl({
    createPageUrl,
    requirementUrl,
    sourceCode,
}: {
    createPageUrl: string;
    requirementUrl: string;
    sourceCode: string;
}): string {
    const target = new URL(createPageUrl);
    target.searchParams.set('requirementUrl', resolveTransflowRequirementUrl(requirementUrl));
    target.searchParams.set('from', sourceCode);
    return target.toString();
}

export function resolveTranslationOrderId(value: string): string | null {
    const trimmed = value.trim();
    if (!trimmed) return null;

    if (!/^https?:\/\//i.test(trimmed)) {
        return trimmed.includes('/') ? null : trimmed;
    }

    try {
        const url = new URL(trimmed);
        const queryId = ['taskId', 'translationOrderId', 'orderId', 'id']
            .map((key) => url.searchParams.get(key)?.trim())
            .find(Boolean);
        if (queryId) return queryId;

        const segments = url.pathname.split('/').filter(Boolean);
        const pathId = segments[segments.length - 1]?.trim();
        if (!pathId || pathId === 'translation-tasks' || pathId === 'terms') return null;
        return decodeURIComponent(pathId);
    } catch {
        return null;
    }
}

export function isSafeExternalHttpUrl(value: string): boolean {
    try {
        const parsed = new URL(value);
        return parsed.protocol === 'https:' || parsed.protocol === 'http:';
    } catch {
        return false;
    }
}

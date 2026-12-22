/** Resolve platform requirement links without changing the host workflow route. */
export function requirementIdFromLink(href: string): string | undefined {
    try {
        const url = new URL(href, window.location.origin);
        if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) return;
        const id = url.searchParams.get('requirementId') || url.searchParams.get('previewRequirementId')
            || url.pathname.match(/\/(?:requirements|requirement-lifecycle)\/([^/]+)(?:\/|$)/)?.[1];
        return id && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(id) ? id : undefined;
    } catch { return; }
}

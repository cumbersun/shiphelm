import { useRequirementQuery } from '@/api/requirementApi';

/** Only the generated source-link description gets the compact preview. */
export function acceptanceSourceURL(value: string, requirementId: string): string | null {
    const document = new DOMParser().parseFromString(value, 'text/html');
    const anchors = document.querySelectorAll('a');
    let candidate = value.trim();
    if (anchors.length === 1 && document.body.textContent?.trim() === anchors[0].textContent?.trim()) {
        candidate = anchors[0].getAttribute('href') ?? '';
    } else if (anchors.length || document.body.children.length) return null;
    try {
        const url = new URL(candidate);
        if (!['http:', 'https:'].includes(url.protocol)) return null;
        const ids = [...url.pathname.split('/'), ...url.searchParams.values()];
        return ids.includes(requirementId) ? url.href : null;
    } catch { return null; }
}

export function AcceptanceRequirementLink({ requirementId, href, taskTitle }: { requirementId: string; href: string; taskTitle: string }) {
    const { data } = useRequirementQuery(requirementId);
    const original = taskTitle.replace(/^【产品验收复核】\s*/, '');
    const fallback = original.match(/^(REQ-\S+)\s+(.+)$/);
    const title = data?.title || fallback?.[2] || '查看源需求';
    const number = data?.requirementNo || fallback?.[1];
    const status = data?.statusText;
    return <div className="mission-acceptance-source-row">
        <span className="mission-acceptance-source-label">需求链接</span>
        <a href={href} target="_blank" rel="noopener noreferrer" className="mission-acceptance-source-link">
            {status ? `【${status}】` : ''}{title}{number ? ` · ${number}` : ''}
        </a>
    </div>;
}

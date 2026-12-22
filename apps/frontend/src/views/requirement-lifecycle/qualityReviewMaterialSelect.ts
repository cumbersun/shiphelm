import type { RequirementArtifactItem } from '@/api/requirementApi';

export type QualityReviewMaterialKind = 'md' | 'link';

export interface QualityReviewMaterialCandidate {
    artifactId: string;
    title: string;
    kind: QualityReviewMaterialKind;
    category: string;
    isFinal: boolean;
}

const LARK_HOST = /(feishu\.cn|larksuite\.com)/i;
const LARK_PATH = /\/(docx|wiki|sheets?|base|minutes)\//i;

function artifactIdOf(item: RequirementArtifactItem): string {
    return String(item.artifactId ?? item.id ?? '').trim();
}

function isMarkdownArtifact(item: RequirementArtifactItem): boolean {
    const format = String(item.format ?? '').trim().toLowerCase();
    const fileName = String(item.fileName ?? item.name ?? '').trim().toLowerCase();
    const mime = String(item.mimeType ?? '').trim().toLowerCase();
    if (format === 'md' || format === 'markdown' || format.includes('markdown')) return true;
    if (fileName.endsWith('.md') || fileName.endsWith('.markdown')) return true;
    if (mime.includes('markdown') || mime === 'text/x-markdown') return true;
    return false;
}

function isEligibleLarkLink(item: RequirementArtifactItem): boolean {
    const kind = String(item.artifact_kind ?? '').trim().toUpperCase();
    if (kind && kind !== 'LINK') return false;
    const url = String(item.source_url ?? '').trim();
    if (!url) return false;
    if (!LARK_HOST.test(url)) return false;
    return LARK_PATH.test(url);
}

export function listQualityReviewMaterialCandidates(
    artifacts: RequirementArtifactItem[],
): QualityReviewMaterialCandidate[] {
    const eligible = artifacts.filter((item) => {
        const kind = String(item.artifact_kind ?? '').trim().toUpperCase();
        if (kind === 'LINK' || isEligibleLarkLink(item)) return isEligibleLarkLink(item);
        if (kind === 'FILE' || !kind) return isMarkdownArtifact(item);
        return false;
    });
    const finals = eligible.filter((item) => String(item.artifact_type ?? '').toUpperCase() === 'FINAL');
    const pool = finals.length > 0 ? finals : eligible;
    return pool
        .map((item) => {
            const artifactId = artifactIdOf(item);
            const title = String(item.name ?? item.fileName ?? '').trim() || artifactId;
            const kind: QualityReviewMaterialKind =
                String(item.artifact_kind ?? '').toUpperCase() === 'LINK' || isEligibleLarkLink(item)
                    ? 'link'
                    : 'md';
            return {
                artifactId,
                title,
                kind,
                category: 'PRD',
                isFinal: String(item.artifact_type ?? '').toUpperCase() === 'FINAL',
            };
        })
        .filter((item) => item.artifactId)
        .sort((a, b) => {
            const left = artifacts.find((row) => artifactIdOf(row) === a.artifactId);
            const right = artifacts.find((row) => artifactIdOf(row) === b.artifactId);
            return (right?.updatedAt ?? 0) - (left?.updatedAt ?? 0);
        });
}

export function isQualityReviewSourceNode(nodeCode?: string | null): boolean {
    return String(nodeCode ?? '').trim().toLowerCase() === 'research_1';
}

export function isQualityReviewWorkItem(item: { workItemType?: string; review?: { reviewType?: string } | null }): boolean {
    return String(item.workItemType ?? '').trim().toLowerCase() === 'review'
        && String(item.review?.reviewType ?? '').trim() === 'REQUIREMENT_QUALITY_REVIEW';
}

/** Keep current selection when still present; otherwise fall back to the first candidate. */
export function resolveQualityReviewMaterialSelection(
    selectedId: string,
    candidates: Array<{ artifactId: string }>,
): string {
    const current = String(selectedId ?? '').trim();
    if (current && candidates.some((item) => item.artifactId === current)) {
        return current;
    }
    return candidates[0]?.artifactId ?? '';
}

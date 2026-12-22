import type { QualityFinding, QualityManualItem } from '@/api/requirementQualityReviewApi';

function normalizeAdviceText(value: string): string {
    return value
        .trim()
        .replace(/\*\*|__|`/g, '')
        .replace(/^\s*(?:\d+[.)、]|[-+*])\s+/, '')
        .replace(/\s+/g, ' ');
}

export function buildQualityAdviceDisplay(finding: QualityFinding): {
    showSuggestion: boolean;
    manualItems: QualityManualItem[];
} {
    if (finding.writePlan.mode !== 'manual_decision') {
        return { showSuggestion: true, manualItems: [] };
    }

    const seenInstructions = new Set<string>();
    const manualItems = (finding.writePlan.manualItems ?? []).filter((item) => {
        const normalized = normalizeAdviceText(item.instruction);
        if (!normalized || seenInstructions.has(normalized)) return false;
        seenInstructions.add(normalized);
        return true;
    });
    const normalizedSuggestion = normalizeAdviceText(finding.suggestion);

    return {
        showSuggestion: !normalizedSuggestion
            || !manualItems.some((item) => normalizeAdviceText(item.instruction) === normalizedSuggestion),
        manualItems,
    };
}

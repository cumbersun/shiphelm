import type { QualityLocation } from '@/api/requirementQualityReviewApi';

export interface QualityLocationRange {
    start: number;
    end: number;
}

function nthIndexOf(text: string, search: string, occurrence: number) {
    let offset = 0;
    let index = -1;
    for (let count = 0; count < occurrence; count += 1) {
        index = text.indexOf(search, offset);
        if (index < 0) return -1;
        offset = index + search.length;
    }
    return index;
}

export function resolveQualityLocationRange(text: string, location?: QualityLocation): QualityLocationRange | null {
    if (!location || !text) return null;
    const quote = location.quote?.trim();
    if (quote) {
        const occurrence = Math.max(1, location.occurrence ?? 1);
        const start = nthIndexOf(text, quote, occurrence);
        if (start >= 0) return { start, end: start + quote.length };
    }
    if (location.lineStart != null) {
        const lines = text.split('\n');
        const firstLine = Math.max(1, location.lineStart);
        const lastLine = Math.max(firstLine, location.lineEnd ?? firstLine);
        if (firstLine <= lines.length) {
            const start = lines.slice(0, firstLine - 1).reduce((total, line) => total + line.length + 1, 0);
            const selected = lines.slice(firstLine - 1, Math.min(lastLine, lines.length)).join('\n');
            return { start, end: start + selected.length };
        }
    }
    const heading = location.headingPath[location.headingPath.length - 1]?.trim();
    if (heading) {
        const start = text.indexOf(heading);
        if (start >= 0) return { start, end: start + heading.length };
    }
    return null;
}

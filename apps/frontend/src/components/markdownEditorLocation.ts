import type { Node as ProseMirrorNode } from '@milkdown/prose/model';

export interface MarkdownEditorLocationTarget {
    quote?: string | null;
    headingPath?: string[] | null;
    occurrence?: number | null;
}

export interface MarkdownEditorLocationHighlight {
    from: number;
    to: number;
    nodeType: string;
    locationIndexes: number[];
}

export interface MarkdownEditorLocationResolution {
    highlights: MarkdownEditorLocationHighlight[];
    missingLocationIndexes: number[];
}

export interface MarkdownEditorMappedLocationValue {
    kind: 'exact';
    headingPath: string[];
    blockId: null;
    lineStart: number | null;
    lineEnd: number | null;
    quote: string;
    occurrence: number;
    confidence: 'high';
}

export interface MarkdownEditorMappedLocation {
    locationIndex: number;
    location: MarkdownEditorMappedLocationValue;
}

interface LocationCandidate {
    from: number;
    to: number;
    nodeType: string;
    normalizedText: string;
    node: ProseMirrorNode;
}

const blockNodeTypes = new Set(['heading', 'paragraph', 'list_item', 'blockquote', 'code_block']);
const tableRowNodeTypes = new Set(['table_row', 'table_header_row']);

export function normalizeMarkdownEditorLocateText(value: string) {
    return value
        .replace(/<br\s*\/?>/gi, ' ')
        .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
        .replace(/<[^>]+>/g, ' ')
        .replace(/\\([\\`*{}\[\]()#+\-.!_|>~])/g, '$1')
        .replace(/[|`*_~]/g, ' ')
        .replace(/(^|\s)#{1,6}\s+/g, '$1')
        .replace(/\s+/g, ' ')
        .trim();
}

function normalizeMarkdownEditorHeadingText(value: string) {
    return normalizeMarkdownEditorLocateText(value)
        .replace(/^§\s*/, '')
        .replace(/^(\d+(?:\.\d+)*)(?:[.、])(?=\s)/, '$1');
}

function tableRowText(node: ProseMirrorNode) {
    const cells: string[] = [];
    node.forEach((cell) => cells.push(cell.textContent));
    return cells.join(' ');
}

function collectCandidates(doc: ProseMirrorNode) {
    const candidates: LocationCandidate[] = [];
    doc.descendants((node, pos) => {
        const nodeType = node.type.name;
        if (!tableRowNodeTypes.has(nodeType) && !blockNodeTypes.has(nodeType)) return true;
        const text = tableRowNodeTypes.has(nodeType) ? tableRowText(node) : node.textContent;
        const normalizedText = normalizeMarkdownEditorLocateText(text);
        if (normalizedText) {
            candidates.push({
                from: pos,
                to: pos + node.nodeSize,
                nodeType,
                normalizedText,
                node,
            });
        }
        return true;
    });
    return candidates;
}

function isMarkdownTableRow(value: string) {
    return value.trim().startsWith('|') && value.trim().endsWith('|');
}

function stripMarkdownListMarker(value: string) {
    return value.replace(/^(?:[-+*]|\d+[.)])\s+/, '').trim();
}

function candidatePriority(candidate: LocationCandidate) {
    switch (candidate.nodeType) {
    case 'table_row': return 0;
    case 'list_item': return 1;
    case 'blockquote': return 2;
    case 'heading': return 3;
    case 'code_block': return 4;
    default: return 5;
    }
}

function resolveQuoteCandidate(candidates: LocationCandidate[], quote: string, occurrence: number) {
    const normalizedQuote = normalizeMarkdownEditorLocateText(quote);
    if (!normalizedQuote) return null;
    const tableRow = isMarkdownTableRow(quote);
    const listItemQuote = stripMarkdownListMarker(normalizedQuote);
    const hasListMarker = listItemQuote !== normalizedQuote;
    const matches = candidates
        .filter((candidate) => tableRow ? tableRowNodeTypes.has(candidate.nodeType) : !tableRowNodeTypes.has(candidate.nodeType))
        .filter((candidate) => (
            tableRow
                ? candidate.normalizedText === normalizedQuote
                : candidate.normalizedText === normalizedQuote
                    || candidate.normalizedText.includes(normalizedQuote)
                    || (hasListMarker && candidate.nodeType === 'list_item' && (
                        candidate.normalizedText === listItemQuote
                        || candidate.normalizedText.includes(listItemQuote)
                    ))
        ));
    const groupedByPosition = new Map<number, LocationCandidate[]>();
    matches.forEach((candidate) => {
        const group = groupedByPosition.get(candidate.from) ?? [];
        group.push(candidate);
        groupedByPosition.set(candidate.from, group);
    });
    const ordered = Array.from(groupedByPosition.values())
        .map((group) => group.sort((left, right) => (
            left.normalizedText.length - right.normalizedText.length
            || candidatePriority(left) - candidatePriority(right)
        ))[0])
        .filter((candidate): candidate is LocationCandidate => Boolean(candidate))
        .sort((left, right) => left.from - right.from);
    return ordered[Math.max(1, occurrence) - 1] ?? null;
}

function resolveHeadingCandidate(candidates: LocationCandidate[], headingPath?: string[] | null) {
    const headingParts = (headingPath ?? [])
        .map(normalizeMarkdownEditorHeadingText)
        .filter(Boolean);
    const heading = headingParts[headingParts.length - 1] ?? '';
    if (!heading) return null;

    const expectedHeadings = [heading];
    const sectionNumber = headingParts[headingParts.length - 2] ?? '';
    if (/^§?\d+(?:\.\d+)*[.、]?$/.test(sectionNumber)) {
        // AI may split "11. 异常与边界场景" into ["11.", "异常与边界场景"].
        // Milkdown keeps the complete heading text, so also try the reconstructed form.
        expectedHeadings.unshift(`${sectionNumber} ${heading}`);
    }

    return candidates.find((candidate) => (
        candidate.nodeType === 'heading'
        && expectedHeadings.includes(normalizeMarkdownEditorHeadingText(candidate.normalizedText))
    )) ?? null;
}

export function resolveMarkdownEditorLocations(
    doc: ProseMirrorNode,
    locations: MarkdownEditorLocationTarget[],
): MarkdownEditorLocationResolution {
    const candidates = collectCandidates(doc);
    const byRange = new Map<string, MarkdownEditorLocationHighlight>();
    const missingLocationIndexes: number[] = [];

    locations.forEach((location, locationIndex) => {
        const quote = location.quote?.trim() ?? '';
        const candidate = (
            quote ? resolveQuoteCandidate(candidates, quote, location.occurrence ?? 1) : null
        ) ?? resolveHeadingCandidate(candidates, location.headingPath);
        if (!candidate) {
            missingLocationIndexes.push(locationIndex);
            return;
        }
        const key = `${candidate.from}:${candidate.to}`;
        const existing = byRange.get(key);
        if (existing) {
            existing.locationIndexes.push(locationIndex);
            return;
        }
        byRange.set(key, {
            from: candidate.from,
            to: candidate.to,
            nodeType: candidate.nodeType,
            locationIndexes: [locationIndex],
        });
    });

    return {
        highlights: Array.from(byRange.values()).sort((left, right) => left.from - right.from),
        missingLocationIndexes,
    };
}

function headingPathAtPosition(doc: ProseMirrorNode, position: number) {
    const headings: Array<{ level: number; title: string }> = [];
    doc.descendants((node, pos) => {
        if (pos > position) return false;
        if (node.type.name !== 'heading') return true;
        const level = Number(node.attrs.level) || 1;
        const title = node.textContent.trim();
        if (!title) return false;
        while (headings.length > 0 && headings[headings.length - 1].level >= level) {
            headings.pop();
        }
        headings.push({ level, title });
        return false;
    });
    return headings.map((heading) => heading.title);
}

function serializeLocationCandidate(
    candidate: LocationCandidate,
    serializeNode: (node: ProseMirrorNode) => string,
) {
    try {
        return serializeNode(candidate.node).trim();
    } catch {
        return '';
    }
}

export function buildMarkdownEditorMappedLocations(
    doc: ProseMirrorNode,
    highlights: MarkdownEditorLocationHighlight[],
    markdown: string,
    serializeNode: (node: ProseMirrorNode) => string,
): MarkdownEditorMappedLocation[] {
    const candidates = collectCandidates(doc);
    const serializedByPosition = new Map<number, string>();
    candidates.forEach((candidate) => {
        serializedByPosition.set(candidate.from, serializeLocationCandidate(candidate, serializeNode));
    });

    const mapped: MarkdownEditorMappedLocation[] = [];
    highlights.forEach((highlight) => {
        const quote = serializedByPosition.get(highlight.from)?.trim() ?? '';
        if (!quote || !markdown.includes(quote)) return;
        const occurrence = candidates
            .filter((candidate) => candidate.from <= highlight.from)
            .filter((candidate) => serializedByPosition.get(candidate.from) === quote)
            .length;
        if (occurrence < 1) return;
        const location: MarkdownEditorMappedLocationValue = {
            kind: 'exact',
            headingPath: headingPathAtPosition(doc, highlight.from),
            blockId: null,
            lineStart: null,
            lineEnd: null,
            quote,
            occurrence,
            confidence: 'high',
        };
        highlight.locationIndexes.forEach((locationIndex) => {
            mapped.push({ locationIndex, location });
        });
    });
    return mapped.sort((left, right) => left.locationIndex - right.locationIndex);
}

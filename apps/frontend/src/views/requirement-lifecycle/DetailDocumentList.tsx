import { Children, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { ChevronDown } from 'lucide-react';
import './detailDocumentList.css';

/** Shared presentation only; each page retains its document data and actions. */
export function DetailDocumentList({ children, resetKey, defaultExpanded = false, collapsedCount = 2, layout = 'compact' }: {
    children: ReactNode;
    resetKey: string;
    defaultExpanded?: boolean;
    collapsedCount?: number;
    layout?: 'compact' | 'cards' | 'list';
}) {
    const previewGrid = layout === 'cards';
    const compact = layout === 'compact';
    const cards = Children.toArray(children);
    const [expanded, setExpanded] = useState(defaultExpanded);
    const moreDocumentsId = useId();
    const gridRef = useRef<HTMLDivElement>(null);
    const [columns, setColumns] = useState(collapsedCount);
    useLayoutEffect(() => {
        const grid = gridRef.current;
        if (!previewGrid || !grid) return;
        const measure = () => {
            if (!grid.clientWidth) return;
            // auto-fill exposes the resolved tracks, including empty columns.
            const tracks = getComputedStyle(grid).gridTemplateColumns;
            if (tracks && tracks !== 'none') setColumns(tracks.trim().split(/\s+/).length);
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(grid);
        return () => observer.disconnect();
    }, [previewGrid]);
    const visibleCount = previewGrid ? columns : collapsedCount;
    const peekCount = previewGrid ? columns : compact ? 2 : 1;
    const remainingCount = Math.max(0, cards.length - visibleCount);

    useEffect(() => {
        setExpanded(defaultExpanded);
    }, [resetKey, defaultExpanded]);

    return <div className={`requirement-documents-panel${previewGrid ? ' doc-preview-panel' : layout === 'list' ? ' doc-list-panel' : ''}`}>
        <div className="requirement-documents-list">
            <div ref={gridRef} id={compact ? undefined : moreDocumentsId} className="requirement-document-grid">
                {!compact && expanded ? cards : cards.slice(0, visibleCount)}
            </div>
            {remainingCount > 0 && <>
                {(compact || !expanded) && <div
                    id={compact ? moreDocumentsId : undefined}
                    className={`requirement-documents-remainder${expanded ? '' : ' requirement-documents-peek'}`}
                    aria-hidden={!expanded || undefined}
                    // Faded cards must not expose hidden actions to keyboard users.
                    {...(!expanded ? { inert: '' } : {})}
                >
                    <div className="requirement-document-grid">{cards.slice(visibleCount, expanded ? undefined : visibleCount + peekCount)}</div>
                </div>}
                <div className="requirement-documents-expand-row">
                    <button type="button" className="requirement-documents-expand"
                        aria-expanded={expanded} aria-controls={moreDocumentsId}
                        onClick={() => setExpanded(value => !value)}>
                        {expanded ? '收起' : `更多（${remainingCount}）`}
                        <ChevronDown size={14} aria-hidden className={expanded ? 'is-expanded' : undefined} />
                    </button>
                </div>
            </>}
        </div>
    </div>;
}

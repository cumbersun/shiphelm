import { useId, useLayoutEffect, useRef, useState, type HTMLAttributes } from 'react';
import { IconChevronDown } from '@/ui/icons';
import './DetailDescriptionPreview.css';

/** Read-only folding only: editing, permissions and saving remain with each field. */
export function DetailDescriptionPreview({ children, resetKey, foldable = true, ...props }: HTMLAttributes<HTMLDivElement> & {
    resetKey: string;
    foldable?: boolean;
}) {
    const root = useRef<HTMLDivElement>(null);
    const content = useRef<HTMLDivElement>(null);
    const id = useId();
    const [expanded, setExpanded] = useState(false);
    const [long, setLong] = useState(false);
    useLayoutEffect(() => { setExpanded(false); }, [resetKey]);
    useLayoutEffect(() => {
        const element = content.current;
        if (!element) return;
        // Avoid folding just one or two extra lines. Recheck after image loads and resizing.
        const measure = () => setLong(foldable && element.getBoundingClientRect().height > 360);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        element.addEventListener('load', measure, true);
        return () => { observer.disconnect(); element.removeEventListener('load', measure, true); };
    }, [children, foldable]);
    const clipped = long && !expanded;
    return <div ref={root} className="detail-description-fold">
        <div id={id} className="detail-description-fold-viewport" data-clipped={clipped || undefined}>
            <div {...props} ref={content} onFocusCapture={event => {
                // A link or code-copy button below the fold must become visible before use.
                if (event.target !== event.currentTarget) setExpanded(true);
                props.onFocusCapture?.(event);
            }}>{children}</div>
        </div>
        {long && <div className="detail-description-fold-actions">
            <button type="button" aria-expanded={expanded} aria-controls={id}
                onClick={event => {
                    event.stopPropagation();
                    setExpanded(!expanded);
                    if (expanded) requestAnimationFrame(() => {
                        if (root.current && root.current.getBoundingClientRect().top < 0) root.current.scrollIntoView({ block: 'start' });
                    });
                }}>
                {expanded ? '收起' : '展开全部'}
                <IconChevronDown size={14} aria-hidden />
            </button>
        </div>}
    </div>;
}

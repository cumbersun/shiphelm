import type { CSSProperties } from 'react';
import './DetailPreviewNavigation.css';

/** Shared BUG-style navigation; the owning drawer controls order and visibility. */
export function DetailPreviewNavigation({
    previousLabel, nextLabel, previousDisabled, nextDisabled, onPrevious, onNext, className = '', style,
}: {
    previousLabel: string;
    nextLabel: string;
    previousDisabled: boolean;
    nextDisabled: boolean;
    onPrevious: () => void;
    onNext: () => void;
    className?: string;
    style?: CSSProperties;
}) {
    return (
        <div className={`detail-preview-navigation ${className}`} style={style}>
            <button type="button" aria-label={previousLabel} disabled={previousDisabled} onClick={onPrevious}>
                <svg width="8" height="6" viewBox="0 0 8 6" fill="none" aria-hidden>
                    <path d="M4 0L8 6H0L4 0Z" fill="currentColor" />
                </svg>
            </button>
            <div className="detail-preview-navigation-divider" aria-hidden />
            <button type="button" aria-label={nextLabel} disabled={nextDisabled} onClick={onNext}>
                <svg width="8" height="6" viewBox="0 0 8 6" fill="none" aria-hidden>
                    <path d="M4 6L0 0H8L4 6Z" fill="currentColor" />
                </svg>
            </button>
        </div>
    );
}

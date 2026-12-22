import type { MouseEvent } from 'react';

export interface SelectClearButtonProps {
    visible: boolean;
    className?: string;
    ariaLabel?: string;
    testId?: string;
    onClear: () => void;
}

/** Matches the clear control rendered by Gate UI Input/Select. */
export function SelectClearButton({
    visible,
    className = '',
    ariaLabel = '清除选择',
    testId,
    onClear,
}: SelectClearButtonProps) {
    const stopMouseEvent = (event: MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
    };

    return (
        <button
            type="button"
            aria-label={ariaLabel}
            aria-hidden={!visible}
            tabIndex={visible ? 0 : -1}
            className={`inline-flex h-6 w-4 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--gui-input-clear-icon-c,var(--color-icon-icon-secondary,#a0a7b0))] ${className} ${visible ? 'pointer-events-auto visible' : 'pointer-events-none invisible'}`}
            data-testid={testId}
            onMouseDown={stopMouseEvent}
            onClick={(event) => {
                stopMouseEvent(event);
                if (visible) onClear();
            }}
        >
            <svg viewBox="0 0 20 20" width="16" height="16" fill="none" aria-hidden>
                <path
                    fillRule="evenodd"
                    clipRule="evenodd"
                    d="M10.0003 18.3334C14.6027 18.3334 18.3337 14.6024 18.3337 10C18.3337 5.39765 14.6027 1.66669 10.0003 1.66669C5.39795 1.66669 1.66699 5.39765 1.66699 10C1.66699 14.6024 5.39795 18.3334 10.0003 18.3334ZM6.46477 7.64301L8.82176 10L6.46474 12.357C6.30203 12.5197 6.30202 12.7836 6.46474 12.9463L7.054 13.5355C7.21672 13.6982 7.48054 13.6982 7.64325 13.5355L10.0003 11.1785L12.3573 13.5356C12.52 13.6983 12.7839 13.6983 12.9466 13.5356L13.5358 12.9463C13.6986 12.7836 13.6986 12.5198 13.5358 12.3571L11.1788 10L13.5358 7.64298C13.6985 7.48026 13.6985 7.21644 13.5358 7.05372L12.9466 6.46446C12.7838 6.30175 12.52 6.30175 12.3573 6.46446L10.0003 8.82149L7.64328 6.4645C7.48056 6.30178 7.21674 6.30178 7.05402 6.4645L6.46477 7.05375C6.30205 7.21647 6.30205 7.48029 6.46477 7.64301Z"
                    fill="currentColor"
                />
            </svg>
        </button>
    );
}

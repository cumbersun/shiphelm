export interface SelectChevronIconProps {
    opened?: boolean;
    className?: string;
    'data-testid'?: string;
}

/** Matches the default line arrow used by Gate UI Select controls. */
export function SelectChevronIcon({
    opened = false,
    className,
    'data-testid': dataTestId,
}: SelectChevronIconProps) {
    return (
        <svg
            viewBox="0 0 17 16"
            className={`size-4 shrink-0 transition-transform duration-150 ${opened ? 'rotate-180' : ''} ${className ?? ''}`}
            fill="none"
            aria-hidden
            data-testid={dataTestId}
        >
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M8.49996 9.00656L12.541 4.77212C12.6752 4.63151 12.8967 4.63151 13.0309 4.77212L13.7365 5.51144C13.8656 5.64671 13.8656 5.86217 13.7365 5.99744L8.74492 11.2279C8.61073 11.3685 8.38919 11.3685 8.255 11.2279L3.26344 5.99744C3.13435 5.86217 3.13435 5.64671 3.26344 5.51144L3.969 4.77212C4.10319 4.63151 4.32473 4.63151 4.45892 4.77212L8.49996 9.00656Z"
                fill="currentColor"
            />
        </svg>
    );
}

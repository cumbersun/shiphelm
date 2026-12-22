interface QualityReviewPendingIconProps {
    className?: string;
}

/** Figma icon_radio_inactive: pending quality-review finding. */
export function QualityReviewPendingIcon({ className }: QualityReviewPendingIconProps) {
    return (
        <svg
            className={className}
            width="20"
            height="20"
            viewBox="0 0 20 20"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            aria-hidden
            focusable="false"
        >
            <path
                d="M16.8328 9.99984C16.8327 6.22604 13.7732 3.16715 9.99935 3.16715C6.22566 3.16733 3.16684 6.22615 3.16667 9.99984C3.16667 13.7737 6.22555 16.8332 9.99935 16.8333C13.7733 16.8333 16.8328 13.7738 16.8328 9.99984ZM18.3327 9.99984C18.3327 14.6022 14.6017 18.3332 9.99935 18.3332C5.39713 18.333 1.66602 14.6021 1.66602 9.99984C1.66619 5.39772 5.39723 1.66668 9.99935 1.6665C14.6016 1.6665 18.3325 5.39761 18.3327 9.99984Z"
                fill="currentColor"
            />
        </svg>
    );
}

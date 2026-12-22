/** Uses the existing icon_copy.svg artwork with theme-aware color. */
export function RequirementCopyIcon({ size = 16, className }: { size?: number; className?: string }) {
    return (
        <svg width={size} height={size} viewBox="0 0 16 16" fill="none" aria-hidden className={className} xmlns="http://www.w3.org/2000/svg">
            <path d="M10.6672 4.73332C10.8263 4.73332 10.9791 4.79658 11.0916 4.9091C11.2042 5.02162 11.2674 5.17445 11.2674 5.33358V13.3336C11.2674 13.6649 10.9985 13.9338 10.6672 13.9338H2.66715C2.33578 13.9338 2.06689 13.6649 2.06689 13.3336V5.33358C2.0669 5.00221 2.33579 4.73332 2.66715 4.73332H10.6672ZM3.26742 12.7333H10.0669V5.93384H3.26742V12.7333ZM13.3338 2.06665C13.493 2.06665 13.6458 2.12991 13.7583 2.24243C13.8708 2.35495 13.9341 2.50778 13.9341 2.66691V10.6669H12.7336V3.26717H5.33382V2.06665H13.3338Z" fill="currentColor"/>
        </svg>
    );
}

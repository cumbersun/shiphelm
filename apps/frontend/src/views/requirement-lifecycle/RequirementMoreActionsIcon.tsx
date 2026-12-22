export function RequirementMoreActionsIcon({
    className,
    size = 20,
}: {
    className?: string;
    size?: number;
}) {
    return (
        <svg
            width={size}
            height={size}
            viewBox="0 0 20 20"
            fill="none"
            aria-hidden
            className={className}
            xmlns="http://www.w3.org/2000/svg"
        >
            <path d="M1.25 8.75H3.75V11.25H1.25V8.75Z" fill="currentColor" />
            <path d="M8.75 8.75H11.25V11.25H8.75V8.75Z" fill="currentColor" />
            <path d="M16.25 8.75H18.75V11.25H16.25V8.75Z" fill="currentColor" />
        </svg>
    );
}

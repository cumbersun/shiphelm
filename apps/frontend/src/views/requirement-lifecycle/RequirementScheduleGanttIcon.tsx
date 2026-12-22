export function RequirementScheduleGanttIcon({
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
            <path
                d="M8.1755 14.7174L4.56466 18.0508C4.2774 18.3159 3.8347 18.3159 3.5474 18.0508L1.74158 16.3841L2.75883 15.2822L4.05522 16.4793L7.15824 13.6156L8.1755 14.7174Z"
                fill="currentColor"
            />
            <path d="M18.3334 17.4998H10V15.8332H18.3334V17.4998Z" fill="currentColor" />
            <path
                d="M8.1755 8.88411L4.56466 12.2174C4.2774 12.4826 3.8347 12.4825 3.5474 12.2174L1.74158 10.5508L2.75883 9.44889L4.05522 10.646L7.15824 7.78223L8.1755 8.88411Z"
                fill="currentColor"
            />
            <path d="M18.3334 10.8332H10V9.1665H18.3334V10.8332Z" fill="currentColor" />
            <path
                d="M8.1755 2.71712L4.56466 6.05046C4.2774 6.31562 3.8347 6.31555 3.5474 6.05046L1.74158 4.38379L2.75883 3.2819L4.05522 4.479L7.15824 1.61523L8.1755 2.71712Z"
                fill="currentColor"
            />
            <path d="M18.3334 4.1665H10V2.49984H18.3334V4.1665Z" fill="currentColor" />
        </svg>
    );
}

export function RequirementDeleteIcon({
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
            <path d="M10.7486 13.3333H9.24797V8.33333H10.7486V13.3333Z" fill="currentColor" />
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M17.4983 5.08301V6.58366H15.3319V16.6667C15.3319 17.0809 14.9958 17.417 14.5816 17.417H5.41496C5.00074 17.417 4.66463 17.0809 4.66463 16.6667V6.58366H2.49829V5.08301H17.4983ZM6.16528 15.9163H13.8313V6.58366H6.16528V15.9163Z"
                fill="currentColor"
            />
            <path d="M13.3316 4.08366H6.66496V2.58301H13.3316V4.08366Z" fill="currentColor" />
        </svg>
    );
}

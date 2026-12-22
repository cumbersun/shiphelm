/** Shared empty person avatar; soften the solid fill to match nearby outline property icons. */
export const PROPERTY_USER_PLACEHOLDER_ICON_FILL = 'var(--color-text-text-secondary, #84888c)';

const USER_PLACEHOLDER_PATH =
    'M20 10C20 15.5228 15.5228 20 10 20C4.47715 20 0 15.5228 0 10C0 4.47715 4.47715 0 10 0C15.5228 0 20 4.47715 20 10ZM6.82861 12.0003C6.29818 12.0003 5.7893 12.2112 5.41422 12.5863L5.01953 12.981C4.7253 13.2752 4.63709 13.7252 4.85107 14.082C5.89966 15.8301 7.81322 17.0003 10 17.0003C12.1868 17.0003 14.1003 15.8301 15.1489 14.082C15.363 13.7252 15.2747 13.2752 14.9805 12.981L14.5858 12.5863C14.2107 12.2112 13.7018 12.0003 13.1714 12.0003H6.82861ZM10 4.25049C8.48124 4.25052 7.25016 5.48156 7.25016 7.00032C7.25029 8.51898 8.48133 9.75013 10 9.75016C11.5187 9.75016 12.7497 8.519 12.7498 7.00032C12.7498 5.48154 11.5188 4.25049 10 4.25049Z';

export function PropertyUserPlaceholderIcon({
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
                fillRule="evenodd"
                clipRule="evenodd"
                d={USER_PLACEHOLDER_PATH}
                fill={PROPERTY_USER_PLACEHOLDER_ICON_FILL}
                fillOpacity={0.65}
            />
        </svg>
    );
}

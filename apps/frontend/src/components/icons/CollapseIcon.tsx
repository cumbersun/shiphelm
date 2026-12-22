/**
 * 取消全屏（收起）图标。与 HeaderExpandIcon 成对使用，
 * BUG 详情与需求详情共用同一份路径数据，避免两处各维护一份。
 */
export function CollapseIcon({
    className,
    size = 20,
}: {
    className?: string;
    size?: number;
} = {}) {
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
                d="M2.58301 16.3742L6.8335 12.1245H4.47754V10.6247H8.5612C9.02114 10.625 9.39453 10.998 9.39453 11.458V15.5409H7.89388V13.1857L3.64421 17.4346L2.58301 16.3742Z"
                fill="currentColor"
            />
            <path
                d="M17.4215 3.6307L13.171 7.88037H15.527V9.38021H11.4433C10.9834 9.37987 10.61 9.0069 10.61 8.54688V4.46403H12.1106V6.81917L16.3603 2.57031L17.4215 3.6307Z"
                fill="currentColor"
            />
        </svg>
    );
}

/**
 * Streamdown 表格工具条的图标覆盖。
 *
 * 库自带的是 lucide 图标，和设计稿对不上；Streamdown 提供了 `icons` 插槽，
 * 这里按 Figma 6152-282869（icon_copy）/ 6152-282870（icon_download）替换。
 * 两张稿都是 14×14 的框、图形四周留白，所以 viewBox 取 14 并按稿子的 inset 摆放。
 */
import type { SVGProps } from 'react';

type IconProps = SVGProps<SVGSVGElement> & { size?: number };

function withSize({ size = 14, ...props }: IconProps) {
    return { width: size, height: size, viewBox: '0 0 14 14', fill: 'none', ...props };
}

/** Figma 6152-282869 icon_copy：10.384 的图形居中放在 14 的框里 */
export function AgentTableCopyIcon(props: IconProps) {
    return (
        <svg aria-hidden xmlns="http://www.w3.org/2000/svg" {...withSize(props)}>
            <g transform="translate(1.8088 1.8088)">
                <path
                    d="M7.52523 2.33333C7.66447 2.33333 7.79819 2.38869 7.89665 2.48714C7.9951 2.5856 8.05046 2.71932 8.05046 2.85856V9.85856C8.05046 10.1485 7.81518 10.3838 7.52523 10.3838H0.525228C0.235278 10.3838 1.06201e-08 10.1485 0 9.85856V2.85856C3.08726e-06 2.56861 0.23528 2.33333 0.525228 2.33333H7.52523ZM1.05046 9.33333H7V3.38379H1.05046V9.33333ZM9.85856 0C9.9978 5.81735e-08 10.1315 0.0553524 10.23 0.153809C10.3284 0.252265 10.3838 0.38599 10.3838 0.525228V7.52523H9.33333V1.05046H2.85856V0H9.85856Z"
                    fill="currentColor"
                />
            </g>
        </svg>
    );
}

/** Figma 6152-282870 icon_download：11.55×11.03 的图形，稿子里左右 8.75%、上 8.33% */
export function AgentTableDownloadIcon(props: IconProps) {
    return (
        <svg aria-hidden xmlns="http://www.w3.org/2000/svg" {...withSize(props)}>
            <g transform="translate(1.225 1.1662)">
                <path
                    d="M1.05046 9.97477H10.5V6.41667H11.5505V10.5C11.5505 10.7899 11.3152 11.0252 11.0252 11.0252H0.525228C0.385989 11.0252 0.252265 10.9699 0.153809 10.8714C0.055352 10.773 0 10.6392 0 10.5V6.41667H1.05046V9.97477Z"
                    fill="currentColor"
                />
                <path
                    d="M6.29647 6.89062L7.73372 5.45337L8.47599 6.19564L6.14266 8.52954C5.93774 8.73446 5.60487 8.73426 5.39982 8.52954L3.07503 6.20475L3.81787 5.46191L5.24601 6.89006V0H6.29647V6.89062Z"
                    fill="currentColor"
                />
            </g>
        </svg>
    );
}

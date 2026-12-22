import { ConcentricRing } from './ConcentricRing';

export interface SectionLoadingProps {
    /** 容器高度，默认 88；数字按 px 处理，也可传 '100%' / '30vh' */
    height?: number | string;
    /** 加载图标尺寸，默认 24 */
    size?: number;
    className?: string;
}

/** 区块级加载占位；与 InlineLoading 共用 Concentric Ring，只保留容器布局差异。 */
export function SectionLoading({ height = 88, size = 24, className }: SectionLoadingProps) {
    return (
        <div
            // shrink-0：在 flex 容器里不被压扁，否则固定高度会失效
            className={`flex w-full shrink-0 items-center justify-center ${className ?? ''}`.trim()}
            // 高度是运行时可变的 prop，Tailwind 编译期扫不到 h-[${x}px]，只能走 inline style
            style={{ height: typeof height === 'number' ? `${height}px` : height }}
        >
            <ConcentricRing size={size} />
        </div>
    );
}

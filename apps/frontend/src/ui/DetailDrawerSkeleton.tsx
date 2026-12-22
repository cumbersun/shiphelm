import { Skeleton } from '@gate/gate-ui';
import './SectionHeaderTitle.css';

/** 左侧内容区的区块正文高度，长短交错更像真实内容 */
const CONTENT_BLOCK_HEIGHTS = [120, 88, 160];
/** 右侧属性栏的字段行数 */
const SIDEBAR_FIELD_COUNT = 8;

/**
 * 需求详情 / BUG 详情抽屉的首屏骨架：上（标题栏）+ 下（左内容区 + 右属性栏）。
 *
 * 几何与两个详情页的真实布局对齐，数据到位时不跳布局：
 * - 标题栏 60px + 1px 分隔线，横向 px-8
 * - 左内容区 py-6 pl-6 pr-10
 * - 右属性栏 284px，只有左边框
 *
 * 用它替代原来的整页转圈（DESIGN.md 第 4 节：结构确定的首屏一律走骨架屏）。
 */
export interface DetailDrawerSkeletonProps {
    /**
     * 是否连标题栏一起占位。默认 true（整个抽屉都还没内容）。
     * 任务详情的标题栏在数据到位前就已经真实渲染了，那里传 false，只占位下半部分。
     */
    withHeader?: boolean;
}

export function DetailDrawerSkeleton({ withHeader = true }: DetailDrawerSkeletonProps = {}) {
    return (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden bg-[var(--detail-drawer-bg,var(--color-bg-primary,var(--app-surface)))]">
            {withHeader ? (
                <>
                    <div className="flex h-[var(--detail-drawer-header-height,60px)] shrink-0 items-center gap-4 px-8">
                        <Skeleton h={20} w={280} />
                        <div className="ml-auto flex shrink-0 items-center gap-2">
                            <Skeleton h={28} w={28} radius={99} />
                            <Skeleton h={28} w={28} radius={99} />
                        </div>
                    </div>
                    <div className="h-px shrink-0 bg-[var(--color-line-divider-strong,var(--app-border))]" aria-hidden />
                </>
            ) : null}

            <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
                <main className="detail-layout-main flex min-h-0 min-w-0 flex-1 flex-col gap-6 py-6 pl-6 pr-10">
                    {CONTENT_BLOCK_HEIGHTS.map((height, index) => (
                        <div key={index} className="flex min-w-0 flex-col gap-2">
                            {/* 与真实标题共用尺寸；装饰条变窄后仍保持正文基线。 */}
                            <div className="flex h-8 shrink-0 items-center gap-[calc(var(--detail-section-indent,11px)-var(--section-header-marker-width,3px))]">
                                <Skeleton h="var(--section-header-marker-height,16px)" w="var(--section-header-marker-width,3px)" radius={1} />
                                <Skeleton h="var(--section-header-font-size,16px)" w={72} />
                            </div>
                            <div className="detail-layout-skeleton-content"><Skeleton h={height} w="100%" radius={8} /></div>
                        </div>
                    ))}
                </main>

                {/* 面板宽度 284px，响应式左侧留白与真实属性面板共用 detailLayout.css */}
                <aside className="detail-properties-skeleton box-border flex w-[284px] shrink-0 flex-col gap-4 border-y-0 border-r-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-4 py-6">
                    {Array.from({ length: SIDEBAR_FIELD_COUNT }, (_, index) => (
                        <div key={index} className="flex items-center gap-3">
                            <div className="shrink-0"><Skeleton h={14} w={64} /></div>
                            <div className="min-w-0 flex-1"><Skeleton h={14} w="100%" /></div>
                        </div>
                    ))}
                </aside>
            </div>
        </div>
    );
}

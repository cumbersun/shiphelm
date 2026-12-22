import { MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';

/** 视图 tab 的占位宽度，长短交错更像真实文案 */
const TAB_WIDTHS = [48, 56, 56, 56];
/** 筛选 / 排序 / 分组 / 存为视图 / 列配置 */
const TOOLBAR_BUTTON_WIDTHS = [64, 72, 64, 88, 72];
/** 列宽比例：首列（名称）最宽，与管理页表格观感一致 */
const COLUMN_FLEX = [3, 1.2, 1, 1.6, 1.4, 1.2];

function Skeleton({ w, h, radius = 4 }: { w: number | string; h: number; radius?: number }) {
    return (
        <div
            aria-hidden="true"
            className="shrink-0 bg-[var(--color-bg-secondary,var(--app-surface-alt))] motion-safe:animate-pulse"
            style={{ width: w, height: h, borderRadius: radius }}
        />
    );
}

/**
 * 视图工具栏骨架：与 LegacyEntityViewToolbar 的 renewal 形态同构 ——
 * 40px 的 tab 行（Gate Tabs sm）+ 右侧主操作，下面一行圆角工具按钮。
 *
 * 视图元数据加载期间用它替代原来的「正在加载固定视图」转圈：高度与真实工具栏一致，
 * 视图就绪时不跳变，也和列表骨架、整页骨架用同一套视觉语言。
 */
export function EntityViewToolbarSkeleton() {
    return (
        <div className="shrink-0">
            <div className="flex h-10 items-center justify-between gap-4">
                <div className="flex items-center gap-4">
                    {TAB_WIDTHS.map((width, index) => (
                        <Skeleton key={index} w={width} h={16} />
                    ))}
                </div>
                <Skeleton w={72} h={32} radius={99} />
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-2">
                <Skeleton w={200} h={32} radius={8} />
                {TOOLBAR_BUTTON_WIDTHS.map((width, index) => (
                    <Skeleton key={index} w={width} h={32} radius={99} />
                ))}
            </div>
        </div>
    );
}

/**
 * 管理页列表骨架：工具栏 + 表头 + 数据行。
 *
 * 用于「整个列表还没法渲染」的阶段（路由懒加载、视图未就绪）。
 * 列表已经渲染、只是数据在加载时，走表格自己的骨架行
 * （DataTable 的 loadingVariant="skeleton" / buildAntdTableSkeleton）。
 */
export function ManagementListSkeleton({ rowCount = 14 }: { rowCount?: number } = {}) {
    return (
        <>
            <EntityViewToolbarSkeleton />
            <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                <div className="h-7 shrink-0 rounded-[4px] bg-[var(--color-bg-secondary,var(--app-surface-alt))]" />
                {Array.from({ length: rowCount }, (_, rowIndex) => (
                    <div key={rowIndex} className="flex h-[44px] shrink-0 items-center gap-4 px-2">
                        {COLUMN_FLEX.map((flex, columnIndex) => (
                            <div key={columnIndex} style={{ flex }} className="min-w-0">
                                <Skeleton w="100%" h={22} />
                            </div>
                        ))}
                    </div>
                ))}
            </div>
        </>
    );
}

/** 列表卡片骨架：ManagementListSkeleton 外面套上管理页的列表容器 */
export function ManagementListCardSkeleton({ rowCount }: { rowCount?: number } = {}) {
    return (
        <section className={`${MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME} !border-0`}>
            <ManagementListSkeleton rowCount={rowCount} />
        </section>
    );
}

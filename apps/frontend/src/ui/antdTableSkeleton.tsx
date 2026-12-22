import { Skeleton } from '@gate/gate-ui';
import type { ColumnsType } from 'antd/es/table';

/** 表格首屏骨架的默认占位行数；与 DataTable 的 skeletonRowCount 保持一致 */
export const TABLE_SKELETON_ROW_COUNT = 8;
/** 骨架条高度；与 DataTable 的骨架单元格保持一致 */
export const TABLE_SKELETON_BAR_HEIGHT = 22;

type SkeletonRow = { id: string };

/**
 * 给 antd Table 生成首屏骨架的 columns 与 dataSource。
 *
 * 自研的 DataTable 走 `loadingVariant="skeleton"`；仍在用 antd Table 的列表
 * （项目管理、需求管理等）用这个工具得到一致的骨架效果。
 *
 * 用法：仅在「加载中且尚无数据」时替换 columns/dataSource，并把 Table 的
 * `loading` 关掉——骨架本身就是加载指示，再叠一层转圈是重复的；同时不要传
 * `onRow`，避免点到占位行。有数据的刷新态保持 antd 原生 loading 遮罩。
 */
export function buildAntdTableSkeleton<T>(
    columns: ColumnsType<T>,
    rowCount: number = TABLE_SKELETON_ROW_COUNT,
) {
    const skeletonColumns = columns.map((column) => {
        // 骨架行是伪数据，没有真实行的判别字段（kind 等）。onCell 常按这些字段做分组行的
        // 跨列合并，留着会让整行塌成一个 td，所以一并清掉。表头保留原样，列宽与拖拽手柄不受影响。
        const { onCell: _onCell, ...rest } = column as typeof column & { onCell?: unknown };
        return {
            ...rest,
            render: () => <Skeleton h={TABLE_SKELETON_BAR_HEIGHT} w="100%" />,
        };
    }) as ColumnsType<T>;

    const skeletonRows = Array.from(
        { length: Math.max(rowCount, 1) },
        (_, index): SkeletonRow => ({ id: `__table-skeleton-${index}` }),
    ) as unknown as readonly T[];

    return { columns: skeletonColumns, dataSource: skeletonRows };
}

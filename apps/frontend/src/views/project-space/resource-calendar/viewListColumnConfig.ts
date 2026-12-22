import type { EntityColumnDef } from '@/components/advanced-entity/advancedEntityTypes';
import { createDefaultEntityViewConfig } from '@/components/advanced-entity/advancedEntityModel';

/** 行操作始终保留在表格右侧，不作为可隐藏的数据列。 */
export const SCHEDULE_VIEW_COLUMNS: EntityColumnDef<unknown>[] = [
    { key: 'name', label: '视图名称', dataType: 'text' },
    { key: 'creator', label: '创建者', dataType: 'user' },
    { key: 'createdAt', label: '创建时间', dataType: 'date' },
    { key: 'visibility', label: '可见性', dataType: 'enum' },
];
export const SCHEDULE_VIEW_DEFAULT_COLUMNS = createDefaultEntityViewConfig(SCHEDULE_VIEW_COLUMNS).columns!;

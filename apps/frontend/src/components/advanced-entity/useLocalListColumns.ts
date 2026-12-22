import { useMemo, useState } from 'react';
import type { EntityColumnConfig, EntityColumnDef } from './advancedEntityTypes';
import { normalizeEntityViewConfig } from './advancedEntityModel';
import { buildEntityListPreferenceStorageKey, loadEntityListPreferences, saveEntityListPreferences, type EntityListPreferenceContext } from './entityListPreferenceStorage';

/** 纯展示列表的本地列偏好，不改变查询或服务端视图。 */
export function useLocalListColumns<Row>(context: EntityListPreferenceContext, columns: EntityColumnDef<Row>[], defaultValue: EntityColumnConfig) {
    const scope = buildEntityListPreferenceStorageKey(context);
    const restored = useMemo(() => {
        const saved = loadEntityListPreferences(context, { fields: [], columns });
        return normalizeEntityViewConfig({ columns: saved?.columns ?? defaultValue }, columns).columns!;
    }, [scope, columns, defaultValue]);
    const [edited, setEdited] = useState<{ scope: string; value: EntityColumnConfig }>();
    const value = edited?.scope === scope ? edited.value : restored;
    const onChange = (next: EntityColumnConfig) => {
        const normalized = normalizeEntityViewConfig({ columns: next }, columns).columns!;
        saveEntityListPreferences(context, { columns: normalized });
        setEdited({ scope, value: normalized });
    };
    return [value, onChange] as const;
}

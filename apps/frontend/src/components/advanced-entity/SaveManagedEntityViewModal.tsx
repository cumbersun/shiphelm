/** Save a business list's current configuration through the managed view creation flow. */
import { cloneElement, useMemo, useState, useRef, useEffect, type ReactElement, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { Alert, Button, showNotification } from '@gate/gate-ui';
import { fetchSpaces } from '@/api/spaceApi';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import { createAllQueryEntityViewStore, searchQueryViewCollaborators } from '@/views/project-space/requirementManagementQueryAdapter';
import { wasErrorToastShown } from '@/utils/errorToast';
import { InlineLoading } from '@/ui/InlineLoading';
import { SaveEntityViewModal } from './SaveEntityViewModal';
import { ViewCreationConfigEditor } from './ViewCreationConfigEditor';
import { omitEntityViewKeyword } from './advancedEntityModel';
import { useViewCatalog } from './useViewManagementData';
import { viewFolderOptions } from './viewManagementTree';
import { invalidateViewManagement } from './viewManagementCache';
import type { EntityKind, EntityViewConfig, EntityViewContext, EntityViewPayload } from './advancedEntityTypes';

const store = createAllQueryEntityViewStore();
const labels: Record<EntityKind, string> = { requirements: '需求', tasks: '任务', projects: '项目', bugs: 'BUG', feedbacks: '反馈' };

export function SaveManagedEntityViewModal({ context, entity, initialConfig, onClose, open = true, presentation = 'modal', trigger, onOpenChange }: {
    context: EntityViewContext;
    entity: EntityKind;
    initialConfig: EntityViewConfig;
    onClose: () => void;
    open?: boolean;
    presentation?: 'modal' | 'popover';
    trigger?: ReactElement<{ disabled?: boolean; 'aria-busy'?: boolean; leftSection?: ReactNode }>;
    onOpenChange?: (open: boolean) => void;
}) {
    const navigate = useNavigate();
    const client = useQueryClient();
    const catalog = useViewCatalog(context, open);
    const spaces = useQuery({ queryKey: ['view-management', 'spaces'], queryFn: () => fetchSpaces({ status: 'ACTIVE', pageSize: 1000 }), enabled: open, staleTime: 5 * 60_000 });
    const [config, setConfig] = useState(() => omitEntityViewKeyword(initialConfig));
    const [sourceSpaceIds, setSourceSpaceIds] = useState(() => context.spaceId ? [context.spaceId] : []);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string>();
    const saveLock = useRef(false);
    useEffect(() => { if (open) { setConfig(omitEntityViewKeyword(initialConfig)); setError(undefined); } }, [open]);
    const initialManagement = useMemo(() => ({ ...defaultViewSettings(), ownership: 'personal' as const, sourceSpaceId: context.spaceId ?? '', sourceSpaceIds: context.spaceId ? [context.spaceId] : [] }), [context.spaceId]);
    const initialSpaces = useMemo(() => context.spaceId ? [context.spaceId] : [], [context.spaceId]);
    const entityOptions = useMemo(() => [{ value: entity, label: labels[entity] }], [entity]);
    const loading = spaces.isPending || catalog.isPending;
    const failed = spaces.isError || catalog.isError;

    const save = async (payload: Pick<EntityViewPayload, 'name' | 'visibility' | 'collaborators' | 'nav' | 'spaceIds' | 'management'>) => {
        if (saveLock.current || saving || failed || loading || !context.spaceId) return false;
        saveLock.current = true;
        setError(undefined);
        setSaving(true);
        try {
            const view = await store.create({ ...payload, entity, config: omitEntityViewKeyword(config),
                management: payload.management ? { ...payload.management,
                    color: (config.colorBy ?? payload.management.color) as QueryViewSettings['color'],
                    columnWidths: config.columns?.widths ?? {}, fixedLeft: config.columns?.fixedLeft ?? [],
                } : undefined,
            }, context);
            try {
                await invalidateViewManagement(client, context, [], { viewId: view.id });
                showNotification({ type: 'success', message: '视图已保存' });
            } catch {
                showNotification({ type: 'error', message: '视图已创建，列表刷新失败，可在详情中继续查看' });
            }
            onClose();
            navigate(`/project-space/view-management/${view.id}?${new URLSearchParams({ spaceId: context.spaceId })}`);
            return true;
        } catch (error) {
            const message = error instanceof Error ? error.message : '视图保存失败';
            setError(message);
            if (presentation !== 'popover' && !wasErrorToastShown(error)) showNotification({ type: 'error', message });
            return false;
        } finally {
            saveLock.current = false;
            setSaving(false);
        }
    };

    return <SaveEntityViewModal canCreateSpaceView={catalog.data?.canCreateSpaceView === true} open={open} presentation={presentation} trigger={trigger && cloneElement(trigger, { disabled: saving || trigger.props.disabled, 'aria-busy': saving || undefined, ...(saving ? { leftSection: <InlineLoading size={14} aria-hidden /> } : {}) })} onOpenChange={onOpenChange} error={error} managementMode title="存为视图" submitText="保存" requiredSpaceId={context.spaceId ?? undefined}
        initialManagement={initialManagement} initialSpaceIds={initialSpaces} entity={entity} entityOptions={entityOptions} entityDisabled
        folderOptions={viewFolderOptions(catalog.data?.folders ?? [])} spaceOptions={spaces.data?.list.map(space => ({ value: space.id, label: space.name })) ?? []}
        searchCollaborators={searchQueryViewCollaborators} showSpaceSelector sourceOptionsLoading={loading || failed} submitting={saving} onSourceSpacesChange={setSourceSpaceIds}
        dataConfiguration={<>{failed ? <Alert type="error" title="视图配置加载失败"><Button type="text" size="xs" onClick={() => { void catalog.refetch(); void spaces.refetch(); }}>重试</Button></Alert> : null}<ViewCreationConfigEditor entity={entity} spaceId={context.spaceId ?? ''} spaceIds={sourceSpaceIds} value={config} onChange={setConfig} /></>}
        onCancel={onClose} onSubmit={save} />;
}

/**
 * @file src/views/project-space/project-manage/detail/useProjectDetailFieldEdit.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情侧栏/表单字段就地编辑状态与保存逻辑
 * @owner miquel-fe
 */
import { useCallback, useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import type { FormInstance } from 'antd/es/form';
import { useQueryClient } from '@tanstack/react-query';
import {
    fetchProjectDetail,
    usePatchProjectMutation,
    type Project,
} from '@/api/requirementApi';
import {
    getBusinessTreeCascaderOptions,
    normalizeBusinessLineSelectionIds,
} from '@/api/parentBusinessApi';
import { showErrorToast } from '@/utils/errorToast';
import {
    buildProjectDetailFieldPatch,
    pickChangedProjectPatch,
    projectToDetailFormValues,
    type ProjectDetailEditKey,
    type ProjectDetailFormValues,
} from './detailFormModel';

export interface UseProjectDetailFieldEditParams {
    projectForDisplay: Project | null;
    detailForm: FormInstance<ProjectDetailFormValues>;
    businessLineOptions: ReturnType<typeof getBusinessTreeCascaderOptions>;
    setOptimisticProject: (project: Project | null) => void;
    effectiveProjectId: string | null;
}

export function useProjectDetailFieldEdit({
    projectForDisplay,
    detailForm,
    businessLineOptions,
    setOptimisticProject,
    effectiveProjectId,
}: UseProjectDetailFieldEditParams) {
    const queryClient = useQueryClient();
    const patchProject = usePatchProjectMutation(effectiveProjectId ?? '');
    const [editingDetailField, setEditingDetailField] = useState<ProjectDetailEditKey | null>(null);
    const [editingDetailFieldNames, setEditingDetailFieldNames] = useState<Array<keyof ProjectDetailFormValues>>([]);
    const editingDetailFieldRef = useRef<ProjectDetailEditKey | null>(null);
    const editingDetailEditorRef = useRef<HTMLDivElement | null>(null);
    const [savingDetailField, setSavingDetailField] = useState(false);
    const [detailSaveError, setDetailSaveError] = useState(false);
    const isSavingDetailFieldRef = useRef(false);
    const isSavingDescriptionRef = useRef(false);
    const failedFieldRequest = useRef<{ patch: Partial<Project>; previous: Project; fields: Array<keyof ProjectDetailFormValues> }>();

    const closeEditingDetailField = useCallback((key: ProjectDetailEditKey | null) => {
        if (editingDetailFieldRef.current !== key) return;
        editingDetailFieldRef.current = null;
        setEditingDetailField(null);
        setEditingDetailFieldNames([]);
    }, []);

    const applyProjectDisplayPatch = useCallback((baseProject: Project, patch: Partial<Project>) => {
        const nextProject: Project = {
            ...baseProject,
            ...patch,
            id: baseProject.id,
            projectKey: baseProject.projectKey,
            updatedAt: patch.updatedAt ?? Date.now(),
        };
        setOptimisticProject(nextProject);
        queryClient.setQueryData<Project>(['project-detail', baseProject.id], (old) => (
            old ? { ...old, ...nextProject } : nextProject
        ));
        queryClient.setQueriesData<{ list?: Project[] }>(
            { queryKey: ['projects'] },
            (old) => {
                if (!old?.list) return old;
                return {
                    ...old,
                    list: old.list.map((item) => (item.id === baseProject.id ? { ...item, ...nextProject } : item)),
                };
            },
        );
        return nextProject;
    }, [queryClient, setOptimisticProject]);

    const handleStartDetailFieldEdit = useCallback((
        key: ProjectDetailEditKey,
        fieldNames: Array<keyof ProjectDetailFormValues>,
    ) => {
        if (!projectForDisplay || isSavingDetailFieldRef.current) return;
        setDetailSaveError(false);
        failedFieldRequest.current = undefined;
        editingDetailFieldRef.current = key;
        detailForm.setFieldsValue(projectToDetailFormValues(projectForDisplay));
        setEditingDetailField(key);
        setEditingDetailFieldNames(fieldNames);
    }, [detailForm, projectForDisplay]);

    const handleCancelDetailFieldEdit = useCallback(() => {
        if (isSavingDetailFieldRef.current) return;
        setDetailSaveError(false);
        failedFieldRequest.current = undefined;
        editingDetailFieldRef.current = null;
        if (projectForDisplay) detailForm.setFieldsValue(projectToDetailFormValues(projectForDisplay));
        setEditingDetailField(null);
        setEditingDetailFieldNames([]);
    }, [detailForm, projectForDisplay]);

    const handleSaveDetailField = useCallback(async (fieldNames: Array<keyof ProjectDetailFormValues>, retry = false) => {
        if (!projectForDisplay || !fieldNames.length || isSavingDetailFieldRef.current) return;
        const isTitleSave = fieldNames.length === 1 && fieldNames[0] === 'name' && !editingDetailFieldRef.current;
        const failed = retry ? failedFieldRequest.current : undefined;
        if (!editingDetailFieldRef.current && !isTitleSave && !failed) return;

        const savingField = editingDetailFieldRef.current;
        const previousProject = failed?.previous ?? projectForDisplay;
        let submittedPatch: Partial<Project> | undefined;
        isSavingDetailFieldRef.current = true;
        setSavingDetailField(true);
        setDetailSaveError(false);
        try {
            if (!failed) await detailForm.validateFields(fieldNames);
            const rawValues = detailForm.getFieldsValue(true);
            const values = fieldNames.includes('collaborationBusinessIds')
                ? {
                    ...rawValues,
                    collaborationBusinessIds: normalizeBusinessLineSelectionIds(
                        businessLineOptions,
                        rawValues.collaborationBusinessIds,
                    ),
                }
                : rawValues;
            const patch = failed?.patch ?? buildProjectDetailFieldPatch(projectForDisplay, values, fieldNames);
            if (!patch) { closeEditingDetailField(savingField); return; }

            submittedPatch = patch;
            const backgroundSelection = fieldNames.every(field => ['status', 'projectType', 'projectLevel', 'approvalDate', 'leadBusinessId', 'collaborationBusinessIds'].includes(field));
            if (backgroundSelection) closeEditingDetailField(savingField);
            applyProjectDisplayPatch(previousProject, patch);
            await patchProject.mutateAsync(patch);
            failedFieldRequest.current = undefined;
            // A refresh failure after a successful write must not turn into a duplicate-save retry.
            const latestProject = await fetchProjectDetail(projectForDisplay.id).catch(() => ({ ...previousProject, ...patch }));
            queryClient.setQueryData<Project>(['project-detail', projectForDisplay.id], latestProject);
            applyProjectDisplayPatch(projectForDisplay, latestProject);
            detailForm.setFieldsValue(projectToDetailFormValues(latestProject));
            closeEditingDetailField(savingField);
        } catch (error: unknown) {
            if (error && typeof error === 'object' && 'errorFields' in error) return;
            applyProjectDisplayPatch(previousProject, previousProject);
            if (submittedPatch) failedFieldRequest.current = { patch: submittedPatch, previous: previousProject, fields: fieldNames };
            setDetailSaveError(true);
            showErrorToast(error, '项目详情保存失败，请重试');
        } finally {
            isSavingDetailFieldRef.current = false;
            setSavingDetailField(false);
        }
    }, [
        applyProjectDisplayPatch,
        businessLineOptions,
        closeEditingDetailField,
        detailForm,
        patchProject,
        projectForDisplay,
        queryClient,
        setOptimisticProject,
    ]);

    const handleSaveProjectDescription = useCallback(async (description: string) => {
        if (!projectForDisplay || isSavingDescriptionRef.current) return;
        if (description === (projectForDisplay.description || projectForDisplay.background || '').trim()) return;

        const previousProject = projectForDisplay;
        const patch: Partial<Project> = { description };
        isSavingDescriptionRef.current = true;
        try {
            applyProjectDisplayPatch(projectForDisplay, patch);
            await patchProject.mutateAsync(patch);
            const latestProject = await fetchProjectDetail(projectForDisplay.id);
            queryClient.setQueryData<Project>(['project-detail', projectForDisplay.id], latestProject);
            applyProjectDisplayPatch(projectForDisplay, latestProject);
            detailForm.setFieldsValue(projectToDetailFormValues(latestProject));
        } catch (error: unknown) {
            setOptimisticProject(previousProject);
            queryClient.setQueryData<Project>(['project-detail', previousProject.id], previousProject);
            showErrorToast(error, '项目描述保存失败，请重试');
            throw error;
        } finally {
            isSavingDescriptionRef.current = false;
        }
    }, [
        applyProjectDisplayPatch,
        detailForm,
        patchProject,
        projectForDisplay,
        queryClient,
        setOptimisticProject,
    ]);

    const handleSaveProjectPatch = useCallback(async (patch: Partial<Project>) => {
        if (!projectForDisplay) return;
        const changedPatch = pickChangedProjectPatch(projectForDisplay, patch);
        if (!changedPatch) return;
        const previousProject = projectForDisplay;
        try {
            applyProjectDisplayPatch(projectForDisplay, changedPatch);
            await patchProject.mutateAsync(changedPatch);
        } catch (error: unknown) {
            setOptimisticProject(previousProject);
            queryClient.setQueryData<Project>(['project-detail', previousProject.id], previousProject);
            showErrorToast(error, '项目详情保存失败，请重试');
            throw error;
        }
    }, [applyProjectDisplayPatch, patchProject, projectForDisplay, queryClient, setOptimisticProject]);

    useEffect(() => {
        editingDetailFieldRef.current = editingDetailField;
    }, [editingDetailField]);

    useEffect(() => {
        if (!editingDetailField) return;

        const focusTimer = window.setTimeout(() => {
            const editor = editingDetailEditorRef.current;
            const focusable = editor?.querySelector<HTMLElement>(
                'input, textarea, .ant-select-selector, .ant-picker, [tabindex]:not([tabindex="-1"])',
            );
            focusable?.focus();
        }, 0);

        return () => window.clearTimeout(focusTimer);
    }, [editingDetailField]);

    useEffect(() => {
        if (!editingDetailField) return;

        const isInsidePopupLayer = (target: EventTarget | null) => {
            if (!(target instanceof Element)) return false;
            return Boolean(target.closest(
                '.ant-select-dropdown, .ant-picker-dropdown, .ant-cascader-dropdown, .ant-dropdown, .ant-popover, .ant-modal-root, [role="listbox"], [data-cascader-panel], [data-testid$="-panel"], .mantine-Select-dropdown, .mantine-Combobox-dropdown, .mantine-Popover-dropdown, [class*="gui_date"]',
            ));
        };

        const isInsideEditor = (target: EventTarget | null) => (
            target instanceof Node && Boolean(editingDetailEditorRef.current?.contains(target))
        );

        const saveIfOutside = (target: EventTarget | null) => {
            if (isInsideEditor(target) || isInsidePopupLayer(target)) return;
            void handleSaveDetailField(editingDetailFieldNames);
        };

        const handleMouseDown = (event: MouseEvent) => {
            saveIfOutside(event.target);
        };

        document.addEventListener('mousedown', handleMouseDown, true);
        return () => {
            document.removeEventListener('mousedown', handleMouseDown, true);
        };
    }, [editingDetailField, editingDetailFieldNames, handleSaveDetailField]);

    const renderEditableField = useCallback(({
        editKey,
        label,
        fieldNames,
        view,
        editor,
        className = '',
    }: {
        editKey: ProjectDetailEditKey;
        label: string;
        fieldNames: Array<keyof ProjectDetailFormValues>;
        view: ReactNode;
        editor: ReactNode;
        className?: string;
    }) => {
        const isEditing = editingDetailField === editKey;
        return (
            <div className={`grid min-h-[38px] grid-cols-[96px_minmax(0,1fr)] gap-3 border-b [border-bottom-style:dashed] [border-bottom-color:var(--app-border)] py-2 last:border-b-0 ${className}`}>
                <span className="pt-1 text-[12px] font-medium text-[var(--app-text-muted)]">{label}</span>
                {isEditing ? (
                    <div
                        ref={editingDetailEditorRef}
                        className="min-w-0"
                        onKeyDown={(event) => {
                            if (event.key === 'Escape') handleCancelDetailFieldEdit();
                            if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') void handleSaveDetailField(fieldNames);
                        }}
                    >
                        {editor}
                    </div>
                ) : (
                    <button
                        type="button"
                        className="w-full min-w-0 rounded px-1 py-1 text-left transition-colors hover:bg-[var(--app-accent-soft)]"
                        onClick={() => handleStartDetailFieldEdit(editKey, fieldNames)}
                    >
                        {view}
                    </button>
                )}
            </div>
        );
    }, [editingDetailField, handleCancelDetailFieldEdit, handleSaveDetailField, handleStartDetailFieldEdit]);

    const renderEditableTimeField = useCallback(({
        editKey,
        label,
        fieldNames,
        view,
        editor,
    }: {
        editKey: ProjectDetailEditKey;
        label: string;
        fieldNames: Array<keyof ProjectDetailFormValues>;
        view: ReactNode;
        editor: ReactNode;
    }) => {
        const isEditing = editingDetailField === editKey;
        return (
            <div className="grid min-h-[32px] grid-cols-[96px_minmax(0,1fr)] items-center border-b [border-bottom-style:dashed] [border-bottom-color:var(--app-border)] py-1.5 text-[12px]">
                <span className="text-[var(--app-text-muted)]">{label}</span>
                {isEditing ? (
                    <div
                        ref={editingDetailEditorRef}
                        className="min-w-0"
                        onKeyDown={(event) => {
                            if (event.key === 'Escape') handleCancelDetailFieldEdit();
                            if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') void handleSaveDetailField(fieldNames);
                        }}
                    >
                        {editor}
                    </div>
                ) : (
                    <button
                        type="button"
                        className="min-w-0 rounded px-1 py-1 text-left transition-colors hover:bg-[var(--app-accent-soft)]"
                        onClick={() => handleStartDetailFieldEdit(editKey, fieldNames)}
                    >
                        {view}
                    </button>
                )}
            </div>
        );
    }, [editingDetailField, handleCancelDetailFieldEdit, handleSaveDetailField, handleStartDetailFieldEdit]);

    const resetFieldEdit = useCallback(() => {
        failedFieldRequest.current = undefined;
        editingDetailFieldRef.current = null;
        setDetailSaveError(false);
        setEditingDetailField(null);
        setEditingDetailFieldNames([]);
    }, []);

    return {
        savingDetailField,
        detailSaveError,
        detailSaveErrorField: failedFieldRequest.current?.fields[0],
        editingDetailField,
        editingDetailEditorRef: editingDetailEditorRef as RefObject<HTMLDivElement | null>,
        handleStartDetailFieldEdit,
        handleCancelDetailFieldEdit,
        handleSaveDetailField,
        retryDetailFieldSave: () => {
            const request = failedFieldRequest.current;
            if (request) void handleSaveDetailField(request.fields, true);
        },
        handleSaveProjectDescription,
        handleSaveProjectPatch,
        renderEditableField,
        renderEditableTimeField,
        resetFieldEdit,
    };
}

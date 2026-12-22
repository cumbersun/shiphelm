import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import { ProjectStatusIcon } from '../../create/projectCreateOptions';
import { ProjectPriorityIcon } from '../../../detail-sidebar/icons';
import { ProjectHealthIcon } from '../sidebar/projectHealthIcons';
import { getProjectDetailStatusMeta } from '../ProjectDetailDrawerModel';
import '@/ui/detailSectionActionButton.css';
/**
 * @file src/views/project-space/project-manage/detail/tabs/ProjectRelatedProjectsSection.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情关联项目列表与新增关联交互。
 * @owner miquel-fe
 */
import { useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Button as GateButton, Checkbox as GateCheckbox, showNotification } from '@gate/gate-ui';
import { Plus } from 'lucide-react';
import {
    AvatarStack,
    DataTable,
    Dialog,
    SearchInput,
    Tag,
    type DataTableColumnDef,
} from '@/ui';
import {
    type Project,
    usePatchProjectMutation,
    useProjectRelatedProjectsQuery,
    useProjectsQuery,
} from '@/api/requirementApi';
import { useProjectEnumsQuery } from '@/api/projectEnumApi';
import { lookupProjectEnumLabelFromMap } from '../../projectEnumModel';
import { toSingleProjectPmoUserIds } from '../../projectRoleCatalog';

import { showErrorToast } from '@/utils/errorToast';
import { DetailSectionTitle, EmptyPanel } from '../components/detailUi';
import { filterProjectsByTitle } from './projectRelatedProjectsModel';

export interface ProjectRelatedProjectsSectionProps {
    projectId?: string;
    spaceId?: string | null;
    active: boolean;
    onOpenProject?: (projectId: string) => void;
    canManageRelatedProjects?: boolean;
}

const ACTION_BUTTON_CLASS = 'detail-section-action-button';

function projectRoleUsers(project: Project, roleKey: 'PDO' | 'PMO') {
    const group = project.members?.find((item) => item.roleKey.toUpperCase() === roleKey);
    if (!group) return [];
    return group.users?.length ? group.users : group.user ? [group.user] : [];
}

function ProjectRoleAvatars({ project, roleKey }: { project: Project; roleKey: 'PDO' | 'PMO' }) {
    const users = projectRoleUsers(project, roleKey);
    const visibleUsers = roleKey === 'PMO'
        ? users.filter((user) => (user.userId || user.id) === toSingleProjectPmoUserIds(users.map((item) => item.userId || item.id || ''))[0]).slice(0, 1)
        : users;
    if (visibleUsers.length === 0) return <span className="text-[12px] text-[var(--color-text-text-tertiary,#afb3b7)]">-</span>;
    return (
        <AvatarStack
            className="align-middle"
            items={visibleUsers.map((user) => ({
                id: user.userId || user.id,
                name: user.username,
                avatarUrl: user.avatarUrl,
            }))}
            maxVisible={3}
            size={24}
            overlap
            ariaLabel={`查看 ${roleKey} 成员`}
        />
    );
}

function ProjectLevelBadge({ value }: { value?: string }) {
    return <EntityPropertyValue icon={<ProjectPriorityIcon />} empty={!value}>{value}</EntityPropertyValue>;
}
function renderProjectStatus(status: string, statusLabels: Record<string, string>) {
    return <EntityPropertyValue icon={<ProjectStatusIcon status={status} />}>{getProjectDetailStatusMeta(status, statusLabels).label}</EntityPropertyValue>;
}

export function ProjectRelatedProjectsSection({
    projectId,
    spaceId,
    active,
    onOpenProject,
    canManageRelatedProjects = false,
}: ProjectRelatedProjectsSectionProps) {
    const queryClient = useQueryClient();
    const [collapsed, setCollapsed] = useState(false);
    const [pickerOpen, setPickerOpen] = useState(false);
    const [projectTitleKeyword, setProjectTitleKeyword] = useState('');
    const [selectedProjectIds, setSelectedProjectIds] = useState<string[]>([]);
    const relatedProjectsQuery = useProjectRelatedProjectsQuery(projectId ?? null, { enabled: active });
    const projectsQuery = useProjectsQuery(
        { spaceId: spaceId ?? undefined },
        { enabled: active && pickerOpen && Boolean(spaceId) },
    );
    const { data: projectEnums } = useProjectEnumsQuery({ enabled: active, showAll: true });
    const patchProject = usePatchProjectMutation(projectId ?? '');
    const relatedProjects = relatedProjectsQuery.data?.list ?? [];
    const relatedProjectIds = useMemo(
        () => new Set(relatedProjects.map((project) => project.id)),
        [relatedProjects],
    );
    const availableProjects = useMemo(
        () => (projectsQuery.data?.list ?? []).filter((project) => project.id !== projectId && !relatedProjectIds.has(project.id)),
        [projectId, projectsQuery.data?.list, relatedProjectIds],
    );
    const filteredAvailableProjects = useMemo(
        () => filterProjectsByTitle(availableProjects, projectTitleKeyword),
        [availableProjects, projectTitleKeyword],
    );
    const statusLabels = useMemo(
        () => Object.fromEntries((projectEnums?.status ?? []).map((item) => [item.key, item.cnValue || item.key])),
        [projectEnums?.status],
    );

    const columns = useMemo<DataTableColumnDef<Project>[]>(() => [
        {
            id: 'name',
            header: '项目标题',
            cell: ({ row }) => (
                <span
                    className={`block truncate ${onOpenProject ? 'text-[var(--color-text-text-primary,var(--app-text))]' : ''}`}
                    title={row.original.name}
                >
                    {row.original.name}
                </span>
            ),
            meta: { width: 240, minWidth: 180, ellipsis: true },
        },
        {
            id: 'projectLevel',
            header: '项目等级',
            cell: ({ row }) => <ProjectLevelBadge value={row.original.projectLevel} />,
            meta: { width: 92 },
        },
        {
            id: 'status',
            header: '项目状态',
            cell: ({ row }) => renderProjectStatus(row.original.status, statusLabels),
            meta: { width: 112 },
        },
        {
            id: 'healthStatus',
            header: '健康度',
            cell: ({ row }) => {
                const healthStatus = row.original.healthStatus;
                if (!healthStatus) return '-';
                const label = lookupProjectEnumLabelFromMap(projectEnums, 'healthStatus', healthStatus, healthStatus);
                return <EntityPropertyValue icon={<ProjectHealthIcon value={healthStatus} />}>{label}</EntityPropertyValue>;
            },
            meta: { width: 112 },
        },
        {
            id: 'businessName',
            header: '主导业务线',
            cell: ({ row }) => row.original.businessName ? (
                <Tag variant="mono" tone="brand" className="max-w-full !text-[12px]">
                    <span className="block min-w-0 truncate" title={row.original.businessName}>
                        {row.original.businessName}
                    </span>
                </Tag>
            ) : '-',
            meta: { width: 150, ellipsis: true },
        },
        {
            id: 'PDO',
            header: 'PDO',
            cell: ({ row }) => <ProjectRoleAvatars project={row.original} roleKey="PDO" />,
            meta: { width: 72 },
        },
        {
            id: 'PMO',
            header: 'PMO',
            cell: ({ row }) => <ProjectRoleAvatars project={row.original} roleKey="PMO" />,
            meta: { width: 72 },
        },
    ], [onOpenProject, projectEnums, statusLabels]);

    const pickerColumns = useMemo<DataTableColumnDef<Project>[]>(() => [
        {
            id: 'selected',
            header: '',
            cell: ({ row }) => (
                <GateCheckbox
                    aria-label={`选择项目 ${row.original.name}`}
                    checked={selectedProjectIds.includes(row.original.id)}
                    onChange={(event) => {
                        const checked = event.currentTarget.checked;
                        setSelectedProjectIds((current) => checked
                            ? [...current, row.original.id]
                            : current.filter((id) => id !== row.original.id));
                    }}
                    onClick={(event) => event.stopPropagation()}
                />
            ),
            meta: { width: 44, stopRowClick: true },
        },
        { id: 'name', header: '项目标题', cell: ({ row }) => row.original.name, meta: { width: 360, minWidth: 240, ellipsis: true } },
        { id: 'status', header: '项目状态', cell: ({ row }) => renderProjectStatus(row.original.status, statusLabels), meta: { width: 140 } },
    ], [selectedProjectIds, statusLabels]);

    const handleAddProjects = async () => {
        if (!projectId || selectedProjectIds.length === 0) return;
        const nextRelatedProjectIds = [...new Set([...relatedProjects.map((project) => project.id), ...selectedProjectIds])];
        try {
            await patchProject.mutateAsync({ relatedProjectIds: nextRelatedProjectIds });
            await queryClient.invalidateQueries({ queryKey: ['project-related-projects', projectId] });
            showNotification({ type: 'success', message: `已关联 ${selectedProjectIds.length} 个项目` });
            setSelectedProjectIds([]);
            setPickerOpen(false);
        } catch (error: unknown) {
            showErrorToast(error, '关联项目失败，请重试');
        }
    };

    return (
        <section className="flex flex-col gap-4">
            <div className="flex h-8 items-center justify-between gap-4">
                <DetailSectionTitle
                    collapsed={collapsed}
                    onToggleCollapse={() => setCollapsed((value) => !value)}
                    label="关联项目"
                >
                    关联项目
                </DetailSectionTitle>
                {canManageRelatedProjects ? (
                    <GateButton
                        type="secondary"
                        aria-label="新增关联项目"
                        className={ACTION_BUTTON_CLASS}
                        onClick={() => {
                            setSelectedProjectIds([]);
                            setProjectTitleKeyword('');
                            setPickerOpen(true);
                        }}
                    >
                        <Plus size={20} strokeWidth={1.8} />
                    </GateButton>
                ) : null}
            </div>

            {!collapsed ? (
                <DataTable<Project>
                    data={relatedProjects}
                    columns={columns}
                    getRowId={(row) => row.id}
                    loading={relatedProjectsQuery.isFetching}
                    loadingVariant="skeleton"
                    skeletonRowCount={5}
                    empty={relatedProjectsQuery.isError
                        ? <EmptyPanel description="关联项目加载失败" />
                        : <EmptyPanel description="暂无关联项目" />}
                    bordered={false}
                    surface={false}
                    minTableWidth={850}
                    onRowClick={onOpenProject ? ({ row }) => onOpenProject(row.original.id) : undefined}
                />
            ) : null}

            <Dialog open={pickerOpen} onOpenChange={(open) => {
                if (open || !patchProject.isPending) setPickerOpen(open);
            }}>
                <Dialog.Content
                    type="lg"
                    zIndex={1200}
                    styles={{ content: { width: 680, maxWidth: 'calc(100vw - 48px)', flex: '0 0 680px' } }}
                    withCloseButton
                    closeOnClickOutside={!patchProject.isPending}
                    closeOnEscape={!patchProject.isPending}
                >
                    <Dialog.Header className="flex w-full items-center px-6 pb-4 pt-6">
                        <h2 className="m-0 text-[18px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">新增关联项目</h2>
                    </Dialog.Header>
                    <div>
                        <div className="mb-3 flex items-center justify-between gap-3">
                            <SearchInput
                                className="max-w-[320px]"
                                styles={{ input: { height: 36, minHeight: 36 } }}
                                placeholder="搜索项目标题"
                                value={projectTitleKeyword}
                                onChange={(event) => setProjectTitleKeyword(event.currentTarget.value)}
                            />
                        </div>
                        <DataTable<Project>
                            data={filteredAvailableProjects}
                            columns={pickerColumns}
                            getRowId={(row) => row.id}
                            loading={projectsQuery.isFetching}
                            loadingVariant="skeleton"
                            empty={<EmptyPanel description="暂无可关联项目" />}
                            maxBodyHeight="min(50vh, 480px)"
                            minTableWidth={560}
                            onRowClick={({ row }) => setSelectedProjectIds((current) => current.includes(row.original.id)
                                ? current.filter((id) => id !== row.original.id)
                                : [...current, row.original.id])}
                        />
                    </div>
                    <Dialog.Footer className="flex w-full justify-end gap-3 px-6 pb-6 pt-4">
                        <Dialog.Close>
                            <GateButton type="secondary" className="!h-9 !min-h-9" disabled={patchProject.isPending}>取消</GateButton>
                        </Dialog.Close>
                        <GateButton
                            type="primary"
                            className="!h-9 !min-h-9"
                            loading={patchProject.isPending}
                            disabled={selectedProjectIds.length === 0}
                            onClick={() => void handleAddProjects()}
                        >
                            关联到项目
                        </GateButton>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </section>
    );
}

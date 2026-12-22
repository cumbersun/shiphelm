import { DetailHeaderTitle } from '@/ui/DetailHeaderTitle';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
/**
 * @file src/views/project-space/project-manage/detail/components/ProjectDetailDrawerHeader.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情抽屉顶栏：标题编辑与操作区（图标对齐需求详情 BoardPageV5）
 * @owner miquel-fe
 */
import { showNotification } from '@gate/gate-ui';
import { InlineLoading } from '@/ui/InlineLoading';
import { DetailNumberCopy, copyDetailNumber } from '@/views/requirement-lifecycle/DetailNumberCopy';
import { ProjectPropertiesToggle } from './ProjectDetailLayout';
import type { Project } from '@/api/requirementApi';
import { copyText } from '@/utils/clipboard';
import { RequirementDeleteIcon } from '@/views/requirement-lifecycle/RequirementDeleteIcon';

export interface ProjectDetailDrawerHeaderProps {
    projectForDisplay: Project;
    isPageMode: boolean;
    isFullscreen: boolean;
    isDetailLoading: boolean;
    detailUrl: string;
    onSaveTitle: (title: string) => Promise<unknown>;
    onSyncFullscreen: (next: boolean) => void;
    onClose: () => void;
    canEditProjectFields?: boolean;
    canDeleteProject?: boolean;
    onDeleteProject?: () => void;
}

export function ProjectDetailDrawerHeader({
    projectForDisplay,
    isPageMode,
    isFullscreen,
    isDetailLoading,
    detailUrl,
    onSaveTitle,
    onSyncFullscreen,
    onClose,
    canEditProjectFields = false,
    canDeleteProject = false,
    onDeleteProject,
}: ProjectDetailDrawerHeaderProps) {
    const projectIdentifier = projectForDisplay.projectNo || projectForDisplay.projectCode || projectForDisplay.projectKey || projectForDisplay.id;
    const actionNode = (
        <div className="requirement-detail-toolbar detail-header-toolbar ml-auto flex shrink-0 items-center">
            <DetailHeaderActions
                propertiesToggle={<ProjectPropertiesToggle />}
                numberCopy={{ label: '复制项目编号', onClick: () => copyDetailNumber(projectIdentifier) }}
                copy={{ onClick: () => void copyText(detailUrl).then(ok => showNotification(ok
                    ? { type: 'success', message: '链接已复制' }
                    : { type: 'error', message: '复制失败' })) }}
                fullscreen={!isPageMode ? { expanded: isFullscreen, onToggle: () => onSyncFullscreen(!isFullscreen) } : undefined}
                more={canDeleteProject ? {
                    items: [{ key: 'delete-project', label: <span>删除项目</span>, icon: <RequirementDeleteIcon size={16} />, onClick: onDeleteProject }],
                    contentProps: { classNames: {
                        content: 'z-[1600] w-44 min-w-44 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-layer-1,var(--app-surface))] p-2 shadow-[0_8px_24px_rgba(15,23,42,0.10)]',
                        item: 'flex h-10 w-full cursor-pointer items-center gap-2 rounded-[6px] px-2 py-0 text-left text-[14px] font-medium leading-5 transition-colors hover:bg-[var(--color-cmpt-input,#f5f6f7)]',
                        icon: 'flex size-5 shrink-0 items-center justify-center',
                        label: 'min-w-0 flex-1',
                    } },
                } : undefined}
                close={{ label: isPageMode ? '返回项目列表' : '关闭', onClick: onClose }}
            />
        </div>
    );

    return (
        <div data-detail-header="" className={`project-detail-header ${isPageMode ? '' : 'detail-header-compact'} flex shrink-0 items-center gap-2 border-b [border-bottom-style:solid] [border-bottom-color:var(--color-line-divider-strong,var(--app-border))] bg-[var(--detail-drawer-bg,var(--color-bg-primary))] px-8 ${isPageMode ? 'h-[60px]' : 'h-[48px]'}`}>
            <DetailHeaderTitle key={projectForDisplay.id} title={projectForDisplay.name} label="项目名称"
                readOnly={!canEditProjectFields} onSave={onSaveTitle} />
            <DetailNumberCopy key={projectIdentifier} className="project-detail-number" value={projectIdentifier} label="项目 ID" />
            {isDetailLoading ? <InlineLoading /> : null}
            {actionNode}
        </div>
    );
}

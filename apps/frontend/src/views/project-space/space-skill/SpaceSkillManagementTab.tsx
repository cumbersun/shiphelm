import { IconLayoutGrid, IconLicense, IconStack2 } from '@/ui/icons';
import { DIALOG_CLOSE_BUTTON_CLASS_NAME } from '@/ui/compactDialogStyles';
import '@/ui/dialogCloseButton.css';
import { HubListHeader, HubListTable, hubColumns } from '@/components/hub/HubList';
import { useAnalyticsView } from '@/lib/analytics/AnalyticsRuntime';
import { SKILL_EVENTS } from '@/lib/analytics';
import { managementFilterSelectClassNames } from '@/components/advanced-entity/managementListStyles';
import styles from '../ProjectSpaceManagementRenewal.module.css';
import scenarioListCloseIcon from '@/assets/hub/scenario-list-close.svg';
import scenarioListCheckIcon from '@/assets/hub/scenario-list-check.svg';
import suitableScenarioIcon from '@/assets/hub/scenario-suitable.svg';
import unsuitableScenarioIcon from '@/assets/hub/scenario-unsuitable.svg';
import { HubCategoryTag, HubScopeTag } from '@/components/HubScopeTag';
import {
    HUB_DETAIL_TOOL_BUTTON_CLASS,
    HubDetailColumns,
    HubDetailFrame,
    HubDetailHeader,
    HubDetailPerson,
    HubDetailPropertyGroup,
    HubDetailPropertyRow,
    HubDetailSection,
    type HubDetailMenuItem,
} from '@/components/hub/HubDetailLayout';
import { IconArrowUp, IconPencil, IconTrash, IconUpload } from '@/ui/icons';
import { DetailNumberCopy } from '@/views/requirement-lifecycle/DetailNumberCopy';
import { isBlankAreaClick } from '@/utils/blankAreaClick';
import { REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH } from '@/views/requirement-lifecycle/requirementDetailPreview';
import { IconTarget as AimOutlinedIcon, IconHierarchy as ApartmentOutlinedIcon, IconClipboardCheck as AuditOutlinedIcon, IconBook as BookOutlinedIcon, IconGitBranch as BranchesOutlinedIcon, IconTool as BuildOutlinedIcon, IconFileText as FileTextOutlinedIcon, IconRepeat as RetweetOutlinedIcon, IconShieldCheck as SafetyCertificateOutlinedIcon, IconStarFilled as StarFilledIcon, IconStar as StarOutlinedIcon, IconUser as UserOutlinedIcon } from '@/ui/icons';
import { copyText } from '@/utils/clipboard';
import { Avatar, Button as GateButton, Input as GateInput, Select as GateSelect, Textarea, showNotification } from '@gate/gate-ui';
import JSZip from 'jszip';
import type { DragEvent, MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import type { SkillOverview, SkillOverviewCard, SkillVisibility, SkillWithCardsItem } from '@/api/spaceSkillApi';
import {
    analyzeGlobalSkillContent,
    useGlobalCreateSkillsWithFileMutation,
    useGlobalDeleteSkillMutation,
    useGlobalPatchSkillVisibilityMutation,
    useGlobalSkillDetailQuery,
    useGlobalPatchSkillsMutation,
    useGlobalPatchSkillsWithFileMutation,
    useGlobalSkillsQuery,
    useSetSkillFavoriteMutation,
} from '@/api/spaceSkillApi';
import { beginSkillFavoriteRequest, endSkillFavoriteRequest } from '@/api/skillFavoriteCache';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { ParsedUploadItem } from './types';
import { stableSkillKey } from './skillKey';
import { DEFAULT_SKILL_CATEGORY, SKILL_CATEGORY_SELECT_OPTIONS, normalizeLegacySkillCategory, type SkillCategory } from './skillCategory';
import { parseSkillFrontmatterMetadata } from './skillFrontmatter';
import { isFavoritedHubSkill, isMineHubSkill, shouldApplyHubCatalogFilters } from './skillHubFilters';
import { formatSkillHubUpdatedAt, skillHubColumnLabels, skillHubUsageLabel, sortSkillHubItems, type HubTab } from './skillHubListPresentation';
import { formatSkillHistoryTime, formatSkillUsageTime, timestampToMs } from './skillTime';
import { collectSkillUploadDroppedFiles, getSkillUploadRelativePath, resolveSkillDropUploadMode, skillUploadDisplayName, type SkillDropUploadMode } from './skillUploadDrop';
import { skillUploaderName } from './skillUploader';
import { DangerConfirmDialog, Dialog, PageHeader, RightDrawer, Tag, type TagCategoryTone } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { DEFAULT_SKILL_VERSION, isSkillVersionInputValid, nextSkillVersion, normalizeSkillVersion, skillVersionLabel } from './skillVersion';
import { UploadSkillModal, type SkillCreateValues } from './UploadSkillModal';
import { UseSkillInTaskDialog } from './UseSkillInTaskDialog';
import { buildSkillTaskExecutionPath } from '@/views/requirement-lifecycle/skillTaskSelection';
import { skillOverviewToTextarea } from './skillOverviewDraft';
import { parseSkillOverviewPreparationItem } from './skillOverviewPreparation';

type DetailTab = 'overview' | 'history' | 'usage';

interface SkillDraftValues {
    skillKey?: string;
    name: string;
    description: string;
    category: SkillCategory;
    version: string;
    changeLog: string;
    visibility: SkillVisibility;
    overview: SkillOverview;
}

function skillDisplayName(skill: Pick<SkillWithCardsItem, 'displayName' | 'name'>): string {
    return skill.displayName?.trim() || skill.name;
}

const visibilityMeta: Record<SkillVisibility, { label: string; short: string; desc: string; tone: string; icon: ReactNode }> = {
    PRIVATE: {
        label: '个人级',
        short: '个人',
        desc: '仅创建者可见可用',
        tone: 'bg-[var(--tag-icon-personal-bg)] text-[var(--tag-icon-personal-fg)]',
        icon: <UserOutlinedIcon size="1em" stroke={1.5} aria-hidden />,
    },
    USERS_GRANTS: {
        label: '个人级',
        short: '个人',
        desc: '仅创建者可见可用',
        tone: 'bg-[var(--tag-icon-personal-bg)] text-[var(--tag-icon-personal-fg)]',
        icon: <UserOutlinedIcon size="1em" stroke={1.5} aria-hidden />,
    },
    PUBLIC: {
        label: '组织级',
        short: '组织',
        desc: '组织内所有人、所有空间可见可用',
        tone: 'bg-[var(--tag-icon-organization-bg)] text-[var(--tag-icon-organization-fg)]',
        icon: <BuildOutlinedIcon size="1em" stroke={1.5} aria-hidden />,
    },
};

const CARD_VISIBILITY_OPTIONS: Array<{ value: SkillVisibility; label: string }> = [
    { value: 'PRIVATE', label: visibilityMeta.PRIVATE.label },
    { value: 'PUBLIC', label: visibilityMeta.PUBLIC.label },
];



function cx(...items: Array<string | false | null | undefined>) {
    return items.filter(Boolean).join(' ');
}

function compactOverviewLines(lines?: string[]) {
    return (lines ?? []).map((line) => line.trim()).filter(Boolean);
}

function compactOverviewCards(cards?: SkillOverviewCard[]) {
    return (cards ?? [])
        .map((card) => ({ title: card.title.trim(), description: card.description.trim() }))
        .filter((card) => card.title && card.description)
        .slice(0, 4);
}

function skillOverviewForDisplay(skill: SkillWithCardsItem, detailOverview?: SkillOverview): SkillOverview {
    const overview = detailOverview ?? skill.overview;
    const legacySuitable = skill.applicableAudienceScenarios
        ?.split(/\n+/)
        .map((line) => line.trim())
        .filter(Boolean) ?? [];
    return {
        oneLineOverview: overview?.oneLineOverview?.trim() || skill.description?.trim() || '暂无简介',
        capabilities: compactOverviewCards(overview?.capabilities),
        outcomes: compactOverviewCards(overview?.outcomes),
        suitableScenarios: compactOverviewLines(overview?.suitableScenarios).length
            ? compactOverviewLines(overview?.suitableScenarios)
            : legacySuitable,
        unsuitableScenarios: compactOverviewLines(overview?.unsuitableScenarios),
        requiredInputs: compactOverviewLines(overview?.requiredInputs),
        expectedOutputs: compactOverviewLines(overview?.expectedOutputs),
    };
}

function SkillOverviewCapabilityCard({ tone, icon, title, description }: { tone: string; icon?: ReactNode; title: string; description: string }) {
    return (
        <article className="flex min-h-[125px] min-w-0 flex-col items-center rounded-xl border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-3 py-4 text-center">
            <span className="flex size-[28px] shrink-0 items-center justify-center rounded-md text-[16px]" style={{ background: tone }}>{icon}</span>
            <div className="mt-3 min-w-0 self-stretch">
                <h5 className="m-0 break-words text-[13px] font-medium leading-[17px] text-[var(--color-text-text-primary,var(--app-text))]" title={title}>{title}</h5>
                <p className="m-0 mt-1.5 break-words text-[11px] font-normal leading-[14px] text-[var(--color-text-text-secondary,#84888c)]" title={description}>{description}</p>
            </div>
        </article>
    );
}

function SkillOverviewScenarioCard({ suitable, lines }: { suitable: boolean; lines: string[] }) {
    return (
        <article className="flex min-h-[191px] min-w-0 flex-col items-center rounded-xl border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-3 py-4">
            <img src={suitable ? suitableScenarioIcon : unsuitableScenarioIcon} alt="" width={32} height={32} className="block size-8 shrink-0" />
            <h5 className="m-0 mt-3 text-[13px] font-medium leading-[17px]">{suitable ? '适合使用' : '不适合使用'}</h5>
            <div className="mt-2 flex max-w-full flex-col items-start gap-2 text-[12px] leading-4 text-[var(--color-text-text-secondary,#84888c)]">
                {lines.length ? lines.map((line) => <span key={line} className="flex max-w-full items-center gap-1"><span className="flex size-[13px] shrink-0 items-center justify-center" aria-hidden>{suitable ? <img src={scenarioListCheckIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" /> : <img src={scenarioListCloseIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" />}</span><span className="break-words" title={line}>{line}</span></span>) : <span className="text-center">暂无数据</span>}
            </div>
        </article>
    );
}

export function SkillOverviewPreparationCard({ title, lines, output = false }: { title: string; lines: string[]; output?: boolean }) {
    const labels = output ? ['工作结果', '依据说明', '风险提示', '待确认项'] : ['必需', '必需', '建议'];
    return (
        <article className="min-h-[231px] min-w-0 rounded-xl border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] p-4">
            <h5 className="m-0 text-[13px] font-medium leading-[17px]">{title}</h5>
            <div className="mt-3 flex flex-col gap-2 text-[12px] leading-4">
                {lines.length ? lines.map((line, index) => {
                    const item = parseSkillOverviewPreparationItem(line, labels[index] || (output ? '结果' : '建议'));
                    return <div key={`${index}-${line}`}>
                        <strong className="font-medium text-[var(--color-text-text-primary,var(--app-text))]"><img src={scenarioListCheckIcon} alt="" width={13} height={13} className="mr-[3px] inline-block size-[13px] align-middle" />{item.title}</strong>
                        {item.description ? <p className="m-0 ml-4 mt-1 break-words text-[var(--color-text-text-secondary,#84888c)]" title={item.description}>{item.description}</p> : null}
                    </div>
                }) : <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">暂无数据</span>}
            </div>
        </article>
    );
}

function isSkillAdminUser(user?: { is_super_admin?: boolean; roles?: string[] } | null) {
    const roles = user?.roles ?? [];
    return Boolean(
        user?.is_super_admin
        || roles.some((role) => ['ADMIN', 'SYSTEM_ADMIN', 'SPACE_ADMIN', 'SUPER_ADMIN'].includes(role.toUpperCase())),
    );
}

function isSkillVisibilityAdminUser(user?: { is_super_admin?: boolean; roles?: string[] } | null) {
    return user?.is_super_admin === true;
}

function canManageSkill(skill: SkillWithCardsItem, user?: { userId?: string; is_super_admin?: boolean; roles?: string[] } | null) {
    return Boolean(isSkillAdminUser(user) || skill.canEdit || (skill.createdBy && skill.createdBy === user?.userId));
}


export function canDeleteSkill(skill: SkillWithCardsItem, user?: { userId?: string; is_super_admin?: boolean; roles?: string[] } | null) {
    if (skill.visibility === 'PUBLIC') {
        return isSkillVisibilityAdminUser(user);
    }
    return canManageSkill(skill, user);
}

function skillTags(skill: SkillWithCardsItem) {
    return [normalizeLegacySkillCategory(skill)];
}

function skillPrimaryTag(skill: SkillWithCardsItem) {
    return skillTags(skill)[0] || DEFAULT_SKILL_CATEGORY;
}

const skillCategoryTone: Record<SkillCategory, TagCategoryTone> = {
    产品: 'green',
    项目管理: 'indigo',
    设计: 'purple',
    数据: 'cyan',
    开发: 'amber',
    测试: 'teal',
    其他: 'slate',
};

function parseSkillMdMetadata(content: string) {
    const normalized = content.replace(/^\ufeff/, '');
    const match = normalized.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/);
    const body = match?.[2]?.trim() ?? normalized.trim();
    const meta = parseSkillFrontmatterMetadata(content);
    return {
        name: meta.name || '',
        description: meta.description
            || body.split('\n').map((line) => line.trim()).find((line) => line && !line.startsWith('#') && !line.startsWith('>'))?.replace(/\*\*/g, '')
            || '',
    };
}

function normalizeSkillArchivePath(path: string) {
    return path.replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
}

function isIgnoredSkillPath(path: string) {
    return path
        .split('/')
        .some((part) => {
            const normalized = part.trim().toLowerCase();
            return normalized === '' || normalized === '__macosx' || normalized === '.ds_store' || normalized.startsWith('._');
        });
}

function skillFileRelativePath(file: File) {
    return getSkillUploadRelativePath(file);
}

async function parseUpdateZipFile(file: File) {
    const zip = await JSZip.loadAsync(file);
    const skillPaths = Object.values(zip.files)
        .filter((entry) => !entry.dir)
        .map((entry) => normalizeSkillArchivePath(entry.name))
        .filter((path) => path && !path.includes('../') && !isIgnoredSkillPath(path) && path.split('/').pop()?.toLowerCase() === 'skill.md')
        .sort();
    if (skillPaths.length > 1) {
        throw new Error('更新 Skill 仅支持单个 Skill，请上传只包含一个 SKILL.md 的 zip');
    }
    const skillPath = skillPaths[0];
    if (!skillPath) {
        throw new Error(`${file.name} 中未找到 SKILL.md`);
    }
    const entry = zip.file(skillPath);
    if (!entry) {
        throw new Error(`${file.name} 中未找到 SKILL.md`);
    }
    const content = await entry.async('string');
    return {
        file,
        fileName: file.name,
        uploadMode: 'zip' as SkillDropUploadMode,
        meta: parseSkillMdMetadata(content),
        content,
    };
}

async function parseUpdateFolderFiles(files: File[]) {
    const validFiles = files.filter((file) => {
        const relative = skillFileRelativePath(file);
        return relative && !relative.includes('../') && !isIgnoredSkillPath(relative);
    });
    const skillFiles = validFiles
        .filter((file) => skillFileRelativePath(file).split('/').pop()?.toLowerCase() === 'skill.md')
        .sort((a, b) => skillFileRelativePath(a).localeCompare(skillFileRelativePath(b)));
    if (skillFiles.length > 1) {
        throw new Error('更新 Skill 仅支持单个 Skill，请选择只包含一个 SKILL.md 的文件夹');
    }
    const skillFile = skillFiles[0];
    if (!skillFile) {
        throw new Error('文件夹中未找到 SKILL.md');
    }
    const rootDir = skillFileRelativePath(validFiles[0]).split('/').filter(Boolean)[0] || 'skill';
    const zip = new JSZip();
    for (const file of validFiles) {
        zip.file(skillFileRelativePath(file), file);
    }
    const zipBlob = await zip.generateAsync({ type: 'blob' });
    const zipFile = new File([zipBlob], `${rootDir}.zip`, { type: 'application/zip' });
    const content = await skillFile.text();
    return {
        file: zipFile,
        fileName: `${rootDir}.zip`,
        uploadMode: 'folder' as SkillDropUploadMode,
        rootDir,
        meta: parseSkillMdMetadata(content),
        content,
    };
}

function SkillModalFieldLabel({ children, required = false }: { children: string; required?: boolean }) {
    return (
        <label className="flex items-center gap-1 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            {required ? <span className="text-[var(--function-error,var(--app-danger))]">*</span> : null}
            {children}
        </label>
    );
}

export function SkillUpdateModal({
    open,
    skill,
    canEdit,
    mode,
    onCancel,
    onSave,
}: {
    open: boolean;
    skill: SkillWithCardsItem;
    canEdit: boolean;
    mode: 'overview' | 'version';
    onCancel: () => void;
    onSave: (values: SkillDraftValues, file?: File) => Promise<void>;
}) {
    const folderInputRef = useRef<HTMLInputElement | null>(null);
    const zipInputRef = useRef<HTMLInputElement | null>(null);
    const analysisRequestRef = useRef(0);
    const [file, setFile] = useState<File | undefined>();
    const [fileName, setFileName] = useState('');
    const [fileDisplayName, setFileDisplayName] = useState('');
    const [name, setName] = useState('');
    const [description, setDescription] = useState('');
    const [category, setCategory] = useState<SkillCategory>(DEFAULT_SKILL_CATEGORY);
    const [version, setVersion] = useState(DEFAULT_SKILL_VERSION);
    const [changeLog, setChangeLog] = useState('');
    const [overviewOneLine, setOverviewOneLine] = useState('');
    const [capabilities, setCapabilities] = useState<SkillOverviewCard[]>([]);
    const [outcomes, setOutcomes] = useState<SkillOverviewCard[]>([]);
    const [suitableScenarios, setSuitableScenarios] = useState('');
    const [unsuitableScenarios, setUnsuitableScenarios] = useState('');
    const [requiredInputs, setRequiredInputs] = useState('');
    const [expectedOutputs, setExpectedOutputs] = useState('');
    const [saving, setSaving] = useState(false);
    const [analyzing, setAnalyzing] = useState(false);

    const initialValues = useMemo<SkillDraftValues>(() => ({
        name: skill.name,
        description: skill.description || '',
        category: normalizeLegacySkillCategory(skill),
        version: nextSkillVersion(skill.version),
        changeLog: '',
        visibility: skill.visibility,
        overview: skillOverviewForDisplay(skill),
    }), [skill]);

    useEffect(() => {
        analysisRequestRef.current += 1;
        setAnalyzing(false);
        if (!open) return;
        setFile(undefined);
        setFileName('');
        setFileDisplayName('');
        setName(initialValues.name);
        setDescription(initialValues.description);
        setCategory(initialValues.category);
        setVersion(initialValues.version);
        setChangeLog(initialValues.changeLog);
        setOverviewOneLine(initialValues.overview.oneLineOverview);
        setCapabilities(initialValues.overview.capabilities ?? []);
        setOutcomes(initialValues.overview.outcomes ?? []);
        setSuitableScenarios(skillOverviewToTextarea(initialValues.overview.suitableScenarios));
        setUnsuitableScenarios(skillOverviewToTextarea(initialValues.overview.unsuitableScenarios));
        setRequiredInputs(skillOverviewToTextarea(initialValues.overview.requiredInputs));
        setExpectedOutputs(skillOverviewToTextarea(initialValues.overview.expectedOutputs));
    }, [initialValues, open]);

    const applyGeneratedOverview = (overview: SkillOverview) => {
        setOverviewOneLine(overview.oneLineOverview ?? '');
        setCapabilities(overview.capabilities ?? []);
        setOutcomes(overview.outcomes ?? []);
        setSuitableScenarios(skillOverviewToTextarea(overview.suitableScenarios));
        setUnsuitableScenarios(skillOverviewToTextarea(overview.unsuitableScenarios));
        setRequiredInputs(skillOverviewToTextarea(overview.requiredInputs));
        setExpectedOutputs(skillOverviewToTextarea(overview.expectedOutputs));
    };

    const updateOverviewCard = (
        cards: SkillOverviewCard[],
        setCards: (next: SkillOverviewCard[]) => void,
        index: number,
        field: keyof SkillOverviewCard,
        value: string,
    ) => {
        const next = Array.from({ length: Math.max(4, cards.length) }, (_, cardIndex) => cards[cardIndex] ?? { title: '', description: '' });
        next[index] = { ...next[index], [field]: value };
        setCards(next);
    };

    const applyParsedFile = async (parsed: { file: File; fileName: string; uploadMode?: SkillDropUploadMode; rootDir?: string; meta: { name: string; description: string }; content: string }) => {
        const nextName = parsed.meta.name || name;
        const nextDescription = parsed.meta.description || description;
        const requestId = ++analysisRequestRef.current;
        setAnalyzing(true);
        try {
            const regeneratedOverview = (await analyzeGlobalSkillContent({ name: nextName, description: nextDescription, content: parsed.content })).overview;
            if (requestId !== analysisRequestRef.current) return;
            setFile(parsed.file);
            setFileName(parsed.fileName);
            setFileDisplayName(skillUploadDisplayName({
                mode: parsed.uploadMode,
                fileName: parsed.fileName,
                rootDir: parsed.rootDir,
            }));
            setName(nextName);
            setDescription(nextDescription);
            applyGeneratedOverview(regeneratedOverview);
            showNotification({ type: 'success', message: 'AI 已分析新版本并重新生成 Skill 概览' });
        } finally {
            if (requestId === analysisRequestRef.current) setAnalyzing(false);
        }
    };

    const handleZipChange = async (selectedFile?: File) => {
        if (!selectedFile) return;
        try {
            await applyParsedFile(await parseUpdateZipFile(selectedFile));
        } catch (error) {
            setAnalyzing(false);
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '解析 zip 文件失败' });
        } finally {
            if (zipInputRef.current) zipInputRef.current.value = '';
        }
    };

    const handleFolderChange = async (files: FileList | null) => {
        const list = Array.from(files ?? []);
        if (list.length === 0) return;
        try {
            await applyParsedFile(await parseUpdateFolderFiles(list));
        } catch (error) {
            setAnalyzing(false);
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '解析文件夹失败' });
        } finally {
            if (folderInputRef.current) folderInputRef.current.value = '';
        }
    };

    const handleDragOver = (event: DragEvent<HTMLDivElement>) => {
        event.preventDefault();
        event.stopPropagation();
        event.dataTransfer.dropEffect = canEdit ? 'copy' : 'none';
    };

    const handleDrop = async (event: DragEvent<HTMLDivElement>) => {
        event.preventDefault();
        event.stopPropagation();
        if (!canEdit || saving || analyzing) return;
        const files = await collectSkillUploadDroppedFiles(event.dataTransfer);
        const mode = resolveSkillDropUploadMode(files);
        if (!mode) return;
        try {
            await applyParsedFile(mode === 'zip'
                ? await parseUpdateZipFile(files[0])
                : await parseUpdateFolderFiles(files));
        } catch (error) {
            setAnalyzing(false);
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '解析文件失败' });
        }
    };

    const handleClose = () => {
        if (saving || analyzing) return;
        analysisRequestRef.current += 1;
        setFile(undefined);
        setFileName('');
        setFileDisplayName('');
        onCancel();
    };

    const handleOk = async () => {
        if (analyzing) return;
        const nextName = name.trim();
        const nextDescription = description.trim();
        const nextVersion = normalizeSkillVersion(version);
        const nextChangeLog = changeLog.trim();

        if (!nextName) {
            showNotification({ type: 'warning', message: '请上传包含名称的 SKILL.md，或保留当前名称' });
            return;
        }
        if (!nextDescription) {
            showNotification({ type: 'warning', message: '请上传包含描述的 SKILL.md，或保留当前描述' });
            return;
        }
        if (!overviewOneLine.trim()) {
            showNotification({ type: 'warning', message: '请填写 Skill 概览' });
            return;
        }
        if (!category) {
            showNotification({ type: 'warning', message: '请选择分类标签' });
            return;
        }
        if (mode === 'version' && !nextVersion) {
            showNotification({ type: 'warning', message: '请输入版本号' });
            return;
        }
        if (mode === 'version' && !isSkillVersionInputValid(nextVersion)) {
            showNotification({ type: 'warning', message: '版本号格式需为 v1.0，且每段最多 2 位数字' });
            return;
        }
        if (mode === 'version' && !nextChangeLog) {
            showNotification({ type: 'warning', message: '请填写更新说明' });
            return;
        }
        if (mode === 'version' && nextChangeLog.length < 10) {
            showNotification({ type: 'warning', message: '更新说明至少 10 字' });
            return;
        }

        setSaving(true);
        try {
            await onSave({
                name: nextName,
                description: nextDescription,
                category,
                version: mode === 'version' ? nextVersion : '',
                changeLog: mode === 'version' ? nextChangeLog : '',
                visibility: skill.visibility,
                overview: {
                    oneLineOverview: overviewOneLine.trim(),
                    capabilities: mode === 'overview' ? capabilities : compactOverviewCards(capabilities),
                    outcomes: mode === 'overview' ? outcomes : compactOverviewCards(outcomes),
                    suitableScenarios: compactOverviewLines(suitableScenarios.split('\n')),
                    unsuitableScenarios: compactOverviewLines(unsuitableScenarios.split('\n')),
                    requiredInputs: compactOverviewLines(requiredInputs.split('\n')),
                    expectedOutputs: compactOverviewLines(expectedOutputs.split('\n')),
                },
            }, file);
            setFile(undefined);
            setFileName('');
            setFileDisplayName('');
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '保存失败' });
        } finally {
            setSaving(false);
        }
    };

    if (mode === 'overview') {
        const textareaStyles = (height: number, multiline = false) => ({
            container: { width: '100%', height, minHeight: height, padding: 0, border: 'none', borderRadius: multiline ? 8 : 6, background: 'var(--color-cmpt-input,#F5F6F7)', boxShadow: 'none' },
            wrapper: { width: '100%', height: '100%' },
            input: { boxSizing: 'border-box' as const, width: '100%', height, minHeight: height, maxHeight: height, padding: multiline ? '12px' : '11px 8px', border: 'none', borderRadius: multiline ? 8 : 6, background: 'transparent', fontSize: 14, fontWeight: 500, lineHeight: multiline ? '21px' : '18px', color: 'var(--color-text-text-primary,#070808)', boxShadow: 'none' },
        });
        const fields = [
            { label: '一句话概览', value: overviewOneLine, setValue: setOverviewOneLine, height: 58 },
            { label: '适合使用', value: suitableScenarios, setValue: setSuitableScenarios, height: 108 },
            { label: '不适合使用', value: unsuitableScenarios, setValue: setUnsuitableScenarios, height: 108 },
            { label: '需要提供', value: requiredInputs, setValue: setRequiredInputs, height: 108 },
            { label: '预期得到', value: expectedOutputs, setValue: setExpectedOutputs, height: 108 },
        ];
        return <Dialog open={open} onOpenChange={(nextOpen) => { if (!nextOpen) handleClose(); }}>
            <Dialog.Content
                type="md"
                title={`编辑 ${skill.displayName || skill.name} 的概览`}
                classNames={{ close: DIALOG_CLOSE_BUTTON_CLASS_NAME }}
                withCloseButton
                closeOnClickOutside={!saving}
                closeOnEscape={!saving}
                styles={{
                    overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                    content: { boxSizing: 'border-box', width: 588, height: 574, maxWidth: 'calc(100vw - 48px)', maxHeight: 'calc(100dvh - 48px)', flex: '0 1 auto', borderRadius: 12, background: 'var(--color-layer-1,var(--app-surface))', padding: 0 },
                    header: { boxSizing: 'border-box', height: 74, flexShrink: 0, padding: '32px 32px 16px', gap: 16 },
                    title: { fontSize: 20, fontWeight: 600, lineHeight: '26px', color: 'var(--color-text-text-primary,#070808)' },
                    close: { width: 24, height: 26, padding: '3px 2px', color: 'var(--color-text-text-secondary,#84888C)' },
                    body: { minHeight: 0, flex: 1, padding: 0, scrollbarWidth: 'none' },
                }}
            >
                <Dialog.Body className="box-border !px-[32px] !pt-[8px] !pb-[16px] [&::-webkit-scrollbar]:hidden">
                    <div className="grid grid-cols-2 gap-x-[16px] gap-y-[24px]">
                        {fields.map(({ label, value, setValue, height }, index) => <div key={label} className={`flex min-w-0 flex-col gap-[4px] ${index === 0 ? 'col-span-2' : ''}`}>
                            <label htmlFor={`skill-overview-${index}`} className="text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,#070808)]">{label}</label>
                            <Textarea id={`skill-overview-${index}`} aria-label={label} value={value} onChange={(event) => setValue(event.currentTarget.value)} disabled={!canEdit || saving} resize="none" styles={textareaStyles(height, index > 0)} style={textareaStyles(height, index > 0).input} />
                        </div>)}
                    </div>
                </Dialog.Body>
                <Dialog.Footer className="!box-border !flex !h-[88px] !w-full !shrink-0 !items-start !justify-end !gap-[12px] !bg-[var(--color-layer-1,var(--app-surface))] !px-[32px] !pb-[32px] !pt-[16px]">
                    <GateButton type="secondary" size="md" w={68} h={40} px={20} radius={99} disabled={saving} onClick={handleClose}>取消</GateButton>
                    <GateButton type="primary" size="md" w={68} h={40} px={20} radius={99} loading={saving} disabled={!canEdit || saving} onClick={() => void handleOk()}>保存</GateButton>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>;
    }

    return (
        <Dialog
            open={open}
            onOpenChange={(nextOpen) => {
                if (!nextOpen) handleClose();
            }}
        >
            <Dialog.Content
                type="md"
                styles={{ content: { width: 588, maxWidth: 'calc(100vw - 48px)', height: 'min(760px, calc(100dvh - 48px))', flex: '0 1 auto', borderRadius: 12 }, body: { minHeight: 0, flex: 1, scrollbarWidth: 'none' } }}
                withCloseButton
                closeOnClickOutside={!saving && !analyzing}
                closeOnEscape={!saving && !analyzing}
            >
                <Dialog.Header className="flex w-full shrink-0 items-start gap-4 px-8 pb-4 pt-8">
                    <div className="min-w-0 flex-1">
                        <h2 className="m-0 text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{mode === 'version' ? '更新 Skill' : '编辑 Skill 概览'}</h2>
                        <p className="m-0 mt-0.5 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                            {mode === 'version' ? '上传后会从 SKILL.md 读取名称与简介，并重新分析 Skill 概览。' : '完整调整 Skill 名称、简介、能力、效果、适用场景、输入和输出。'}
                        </p>
                    </div>
                </Dialog.Header>
                <Dialog.Body>
                    <div className="flex flex-col gap-6 pb-20 [&::-webkit-scrollbar]:hidden">
                        {mode === 'version' ? <div className="flex flex-col gap-1">
                            <SkillModalFieldLabel>Skill 文件</SkillModalFieldLabel>
                            <div
                                className="flex h-[222px] w-full flex-col items-center justify-center gap-4 rounded-[8px] border border-dashed border-transparent bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-8 text-center transition-colors hover:border-[var(--color-text-text-primary,#070808)]"
                                onDragOver={handleDragOver}
                                onDrop={(event) => void handleDrop(event)}
                            >
                                <FileTextOutlinedIcon size={46} stroke={1.5} className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]" aria-hidden />
                                <div className="flex w-full flex-col items-center gap-2 text-center">
                                    <div className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                                        {analyzing ? 'AI 正在分析 SKILL.md…' : fileName ? `已选择 ${fileDisplayName || fileName}` : '拖拽文件夹或 zip 包到此处'}
                                    </div>
                                    <div className="text-[12px] font-normal leading-[1.5] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                        请确保文件夹或压缩包中包含且仅包含一个 SKILL.md 文件。
                                    </div>
                                </div>
                                <div className="flex items-center gap-4">
                                    <GateButton type="primary" size="xs" disabled={!canEdit || saving || analyzing} onClick={() => folderInputRef.current?.click()}>
                                        选择文件夹
                                    </GateButton>
                                    <GateButton type="white" size="xs" disabled={!canEdit || saving || analyzing} onClick={() => zipInputRef.current?.click()}>
                                        选择 zip 文件
                                    </GateButton>
                                </div>
                                <input
                                    ref={folderInputRef}
                                    type="file"
                                    className="hidden"
                                    multiple
                                    disabled={!canEdit || saving}
                                    onChange={(event) => void handleFolderChange(event.target.files)}
                                    {...({ webkitdirectory: 'true', directory: 'true' } as Record<string, string>)}
                                />
                                <input
                                    ref={zipInputRef}
                                    type="file"
                                    className="hidden"
                                    accept=".zip,application/zip"
                                    disabled={!canEdit || saving}
                                    onChange={(event) => void handleZipChange(event.target.files?.[0])}
                                />
                            </div>
                        </div> : null}

                        <div className="flex flex-col gap-4">
                            <div className="flex flex-col gap-1">
                                <SkillModalFieldLabel required>名称</SkillModalFieldLabel>
                                <GateInput type="primary" size="md" disabled={!canEdit} value={name} placeholder="从 SKILL.md 自动提取，可手动调整" className="w-full" styles={{ input: { borderRadius: 6, background: 'var(--color-cmpt-input,var(--app-surface-alt))' } }} onChange={(event) => setName(event.currentTarget.value)} />
                            </div>
                            <div className="flex flex-col gap-1">
                                <SkillModalFieldLabel required>描述</SkillModalFieldLabel>
                                <Textarea disabled={!canEdit} value={description} placeholder="从 SKILL.md 自动提取，可手动调整" resize="none" className="w-full" style={{ height: 64, minHeight: 64, borderRadius: 8, background: 'var(--color-cmpt-input,var(--app-surface-alt))' }} onChange={(event) => setDescription(event.currentTarget.value)} />
                            </div>
                            <div className="flex flex-col gap-4 rounded-lg border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-4">
                                <div className="flex items-start justify-between gap-4">
                                    <div>
                                        <h3 className="m-0 text-[14px] font-semibold">Skill 概览</h3>
                                        <p className="m-0 mt-1 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">所有内容均可手动修改。</p>
                                    </div>

                                </div>
                                <div className="flex flex-col gap-1"><SkillModalFieldLabel required>一句话概览</SkillModalFieldLabel><Textarea disabled={!canEdit} value={overviewOneLine} resize="none" style={{ minHeight: 64 }} onChange={(event) => setOverviewOneLine(event.currentTarget.value)} /></div>
                                {([
                                    { title: '可以帮你完成', cards: capabilities, setCards: setCapabilities },
                                    { title: '预期效果', cards: outcomes, setCards: setOutcomes },
                                ] as const).map((section) => (
                                    <div key={section.title} className="flex flex-col gap-2">
                                        <SkillModalFieldLabel>{section.title}</SkillModalFieldLabel>
                                        <div className="grid grid-cols-2 gap-3">
                                            {Array.from({ length: 4 }, (_, index) => {
                                                const card = section.cards[index] ?? { title: '', description: '' };
                                                return (
                                                    <div key={index} className="flex min-w-0 flex-col gap-2 rounded-lg border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-3">
                                                        <GateInput
                                                            type="primary"
                                                            size="sm"
                                                            disabled={!canEdit}
                                                            value={card.title}
                                                            placeholder={`${section.title}标题 ${index + 1}`}
                                                            className="w-full"
                                                            onChange={(event) => updateOverviewCard(section.cards, section.setCards, index, 'title', event.currentTarget.value)}
                                                        />
                                                        <Textarea
                                                            disabled={!canEdit}
                                                            value={card.description}
                                                            placeholder="补充说明"
                                                            resize="none"
                                                            style={{ minHeight: 58 }}
                                                            onChange={(event) => updateOverviewCard(section.cards, section.setCards, index, 'description', event.currentTarget.value)}
                                                        />
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    </div>
                                ))}
                                <div className="grid grid-cols-2 gap-3">
                                    <div className="flex flex-col gap-1"><SkillModalFieldLabel>适合使用</SkillModalFieldLabel><Textarea disabled={!canEdit} value={suitableScenarios} resize="none" style={{ minHeight: 108 }} onChange={(event) => setSuitableScenarios(event.currentTarget.value)} /></div>
                                    <div className="flex flex-col gap-1"><SkillModalFieldLabel>不适合使用</SkillModalFieldLabel><Textarea disabled={!canEdit} value={unsuitableScenarios} resize="none" style={{ minHeight: 108 }} onChange={(event) => setUnsuitableScenarios(event.currentTarget.value)} /></div>
                                    <div className="flex flex-col gap-1"><SkillModalFieldLabel>需要提供</SkillModalFieldLabel><Textarea disabled={!canEdit} value={requiredInputs} placeholder="每行一项，格式：标题｜说明" resize="none" style={{ minHeight: 108 }} onChange={(event) => setRequiredInputs(event.currentTarget.value)} /></div>
                                    <div className="flex flex-col gap-1"><SkillModalFieldLabel>预期得到</SkillModalFieldLabel><Textarea disabled={!canEdit} value={expectedOutputs} placeholder="每行一项，格式：标题｜说明" resize="none" style={{ minHeight: 108 }} onChange={(event) => setExpectedOutputs(event.currentTarget.value)} /></div>
                                </div>
                            </div>
                            <div className="flex flex-col gap-1">
                                <SkillModalFieldLabel required>分类标签</SkillModalFieldLabel>
                                <GateSelect disabled={!canEdit} data={SKILL_CATEGORY_SELECT_OPTIONS} value={category} placeholder="请选择分类标签" className="w-full" classNames={{ wrapper: '!w-full', input: '!h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,var(--app-surface-alt))] !px-2 !py-[11px] !text-[14px] !font-medium !leading-[1.3] !text-[var(--color-text-text-primary,var(--app-text))] placeholder:!text-[var(--color-text-text-secondary,#84888c)]' }} onChange={(value: string | null) => setCategory((value as SkillCategory | null) ?? DEFAULT_SKILL_CATEGORY)} />
                            </div>
                            {mode === 'version' ? <div className="flex flex-col gap-1">
                                <SkillModalFieldLabel required>版本号</SkillModalFieldLabel>
                                <GateInput type="primary" size="md" disabled={!canEdit} value={version} placeholder="v1.0" className="w-full" styles={{ input: { borderRadius: 6, background: 'var(--color-cmpt-input,var(--app-surface-alt))' } }} onChange={(event) => setVersion(event.currentTarget.value)} />
                                <p className="m-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">默认版本号自增；如需跳版本可手动修改，保存时后端会校验版本号是否可用。</p>
                            </div> : null}
                            {mode === 'version' ? <div className="flex flex-col gap-1">
                                <SkillModalFieldLabel required>更新说明</SkillModalFieldLabel>
                                <Textarea disabled={!canEdit} value={changeLog} placeholder="本次更新改了什么？保存后将写入版本历史" resize="none" className="w-full" style={{ height: 88, minHeight: 88, borderRadius: 8, background: 'var(--color-cmpt-input,var(--app-surface-alt))' }} onChange={(event) => setChangeLog(event.currentTarget.value)} />
                                <p className="m-0 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">至少 10 字，保存后写入版本历史。</p>
                            </div> : null}
                        </div>
                    </div>
                </Dialog.Body>

                <Dialog.Footer className="flex w-full shrink-0 justify-end gap-3 px-8 pb-8 pt-4">
                    <GateButton type="secondary" size="md" disabled={saving || analyzing} onClick={handleClose}>取消</GateButton>
                    <GateButton type="primary" size="md" loading={saving || analyzing} disabled={!canEdit} onClick={() => void handleOk()}>{analyzing ? 'AI 分析中' : '保存'}</GateButton>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}

export interface SpaceSkillManagementTabProps {
    uploadOpen: boolean;
    onUploadOpenChange: (open: boolean) => void;
}

export function SpaceSkillManagementTab({ uploadOpen, onUploadOpenChange }: SpaceSkillManagementTabProps) {
    const navigate = useNavigate();
    const user = useCurrentUserStore((s) => s.user);
    const skillsQuery = useGlobalSkillsQuery();
    const createSkillsWithFile = useGlobalCreateSkillsWithFileMutation();
    const patchSkills = useGlobalPatchSkillsMutation();
    const patchSkillsWithFile = useGlobalPatchSkillsWithFileMutation();
    const patchSkillVisibility = useGlobalPatchSkillVisibilityMutation();
    const deleteSkill = useGlobalDeleteSkillMutation();
    const setSkillFavorite = useSetSkillFavoriteMutation();
    const [searchDraft, setSearchDraft] = useState('');
    const [hubTab, setHubTab] = useState<HubTab>('all');
    const [tagFilters, setTagFilters] = useState<SkillCategory[]>([]);
    const [levelFilters, setLevelFilters] = useState<SkillVisibility[]>([]);
    const [selectedSkillId, setSelectedSkillId] = useState<string | null>(null);
    const favoritePendingRef = useRef(new Set<string>());
    const [favoritePendingSkillIds, setFavoritePendingSkillIds] = useState<Set<string>>(() => new Set());
    const [detailDrawerOpen, setDetailDrawerOpen] = useState(false);
    const [detailExpanded, setDetailExpanded] = useState(false);
    const [detailTab, setDetailTab] = useState<DetailTab>('overview');
    const [editTarget, setEditTarget] = useState<SkillWithCardsItem | null>(null);
    const [editMode, setEditMode] = useState<'overview' | 'version'>('version');
    const [deleteTarget, setDeleteTarget] = useState<SkillWithCardsItem | null>(null);
    const [useInTaskSkill, setUseInTaskSkill] = useState<SkillWithCardsItem | null>(null);
    const ignoreNextDetailDrawerCloseRef = useRef(false);

    const skills = useMemo(() => skillsQuery.data?.list ?? [], [skillsQuery.data?.list]);
    const selected = useMemo(() => skills.find((skill) => skill.skillId === selectedSkillId) ?? null, [selectedSkillId, skills]);
    const selectedSkillDetailQuery = useGlobalSkillDetailQuery(selectedSkillId, selected?.spaceId);
    useAnalyticsView(SKILL_EVENTS.PREVIEW_OPEN, detailDrawerOpen ? selected?.skillId : undefined, { skill_id: selected?.skillId, source: 'skillhub' });

    const sortedSkills = useMemo(() => {
        return sortSkillHubItems(skills, 'recent');
    }, [skills]);

    const hubList = useMemo(() => {
        const kw = searchDraft.trim().toLowerCase();
        const applyCatalogFilters = shouldApplyHubCatalogFilters(hubTab);
        return sortedSkills.filter((skill) => {
            if (hubTab === 'mine' && !isMineHubSkill(skill, user)) return false;
            if (hubTab === 'favorited' && !isFavoritedHubSkill(skill)) return false;
            if (applyCatalogFilters && tagFilters.length && !tagFilters.some((tag) => skillTags(skill).includes(tag))) return false;
            if (applyCatalogFilters && levelFilters.length && !levelFilters.includes(skill.visibility)) return false;
            if (!kw) return true;
            return [skill.name, skill.displayName, skill.description, skill.skillKey]
                .filter(Boolean)
                .some((value) => String(value).toLowerCase().includes(kw));
        });
    }, [hubTab, levelFilters, searchDraft, sortedSkills, tagFilters, user]);

    const toggleFavorite = async (skill: SkillWithCardsItem) => {
        const skillId = skill.skillId.trim();
        if (!skillId || !beginSkillFavoriteRequest(favoritePendingRef.current, skillId)) return;
        setFavoritePendingSkillIds(new Set(favoritePendingRef.current));
        const favorite = !skill.isFavorited;
        try {
            await setSkillFavorite.mutateAsync({ skillId, favorite });
            showNotification({ type: 'success', message: favorite ? '已收藏 Skill' : '已取消收藏' });
        } catch {
            showNotification({ type: 'error', message: '收藏失败，请重试' });
        } finally {
            endSkillFavoriteRequest(favoritePendingRef.current, skillId);
            setFavoritePendingSkillIds(new Set(favoritePendingRef.current));
        }
    };

    const handleCreate = async (item: ParsedUploadItem, values: SkillCreateValues) => {
        const file = item.sourceZipFile || item.files[0];
        if (!file) {
            throw new Error('请先选择 Skill 文件夹或 zip 文件');
        }
        const body = {
            skills: [{
                skillKey: stableSkillKey(values.skillKey),
                name: values.name,
                displayName: values.name,
                description: values.description,
                category: values.category,
                version: values.version,
                changeLog: `创建 Skill ${DEFAULT_SKILL_VERSION}`,
                visibility: values.visibility,
                usageFlows: [],
                applicableAudienceScenarios: values.overview.suitableScenarios.join('\n'),
                overview: values.overview,
                templateNodeIds: [],
                extraFolder: item.folderName,
                extraSource: item.skillPath,
                extraFrontmatterName: item.parsedSkillKey || item.parsedName,
                skillDir: item.skillDir,
                skillPath: item.skillPath,
            }],
        };
        const result = await createSkillsWithFile.mutateAsync({ body, file });
        if (result.failed?.length) {
            throw new Error(result.failed.map((item) => item.reason).filter(Boolean).join('；') || '创建失败');
        }
        showNotification({ type: 'success', message: '已创建 Skill' });
        onUploadOpenChange(false);
    };

    const handleEdit = async (values: SkillDraftValues, file?: File) => {
        if (!editTarget) return;
        const body = {
            skills: [{
                skillId: editTarget.skillId,
                name: values.name,
                displayName: values.name,
                description: values.description,
                category: values.category,
                version: values.version,
                changeLog: values.changeLog,
                applicableAudienceScenarios: values.overview.suitableScenarios.join('\n'),
                overview: values.overview,
                usageFlows: [],
                templateNodeIds: [],
            }],
        };
        const result = file ? await patchSkillsWithFile.mutateAsync({ body, file }) : await patchSkills.mutateAsync(body);
        if (result.failed?.length) {
            throw new Error(result.failed.map((item) => item.reason).filter(Boolean).join('；') || '保存失败');
        }
        showNotification({ type: 'success', message: '已保存 Skill' });
        ignoreNextDetailDrawerCloseRef.current = false;
        setEditTarget(null);
    };

    const handleDelete = async () => {
        if (!deleteTarget) return;
        setSelectedSkillId(null);
        setDetailDrawerOpen(false);
        await deleteSkill.mutateAsync(deleteTarget.skillId);
        showNotification({ type: 'success', message: 'Skill删除成功' });
        setDeleteTarget(null);
    };


    const openSkill = (skill: SkillWithCardsItem) => {
        setSelectedSkillId(skill.skillId);
        setDetailTab('overview');
        setDetailExpanded(false);
        setDetailDrawerOpen(true);
    };

    const closeSkillDrawer = () => {
        setDetailDrawerOpen(false);
        setDetailExpanded(false);
        setSelectedSkillId(null);
    };

    const handleDetailDrawerOpenChange = (open: boolean) => {
        if (open) {
            setDetailDrawerOpen(true);
            return;
        }
        if (ignoreNextDetailDrawerCloseRef.current) return;
        if (editTarget || useInTaskSkill || deleteTarget) return;
        closeSkillDrawer();
    };

    // 与需求详情一致：抽屉不遮罩背景，点击列表区域的非交互空白处关闭；行与表头继续切换/排序。
    const handleBodyClick = (event: ReactMouseEvent<HTMLElement>) => {
        if (!detailDrawerOpen || !isBlankAreaClick(event)) return;
        if ((event.target as Element).closest('[data-row-id], thead')) return;
        handleDetailDrawerOpenChange(false);
    };

    const openSkillEditModal = (skill: SkillWithCardsItem, mode: 'overview' | 'version' = 'version') => {
        ignoreNextDetailDrawerCloseRef.current = true;
        setEditMode(mode);
        setEditTarget(skill);
    };

    const openUseInTaskDialog = (skill: SkillWithCardsItem) => {
        ignoreNextDetailDrawerCloseRef.current = true;
        setUseInTaskSkill(skill);
    };

    const enterTaskWithSkill = (task: Parameters<typeof buildSkillTaskExecutionPath>[0], skill: SkillWithCardsItem) => {
        ignoreNextDetailDrawerCloseRef.current = false;
        setUseInTaskSkill(null);
        closeSkillDrawer();
        navigate(buildSkillTaskExecutionPath(task, { skillId: skill.skillId, skillKey: skill.skillKey }));
    };

    const upgradeSkillVisibility = (skill: SkillWithCardsItem) => {
        void patchSkillVisibility.mutateAsync({
            skillId: skill.skillId,
            body: { visibility: 'PUBLIC' },
        }).then(() => {
            showNotification({ type: 'success', message: '已升级为组织级，并记录操作日志' });
        }).catch((error) => {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '升级组织级失败' });
        });
    };

    const renderCategoryTag = (skill: SkillWithCardsItem, useScenario = false) => {
        const category = skillPrimaryTag(skill);
        return <HubCategoryTag tone={skillCategoryTone[category]} label={useScenario ? skillHubUsageLabel(skill) : category} />;
    };

    const hubColumnLabels = skillHubColumnLabels(hubTab);
    const skillTimeValue = (skill: SkillWithCardsItem) => hubTab === 'all' ? skill.updatedAt ?? skill.createdAt : skill.createdAt;
    // 各列与需求列表共用单元格（标题、人员、时间、计数、收藏），表头沿用各 Tab 的既有文案。
    const skillHubColumns = [
        { ...hubColumns.name<SkillWithCardsItem>({ header: hubColumnLabels[0], getName: skillDisplayName, icon: <IconLicense size={16} stroke={1.5} /> }) },
        hubColumns.description<SkillWithCardsItem>((skill) => skill.description),
        hubColumns.custom<SkillWithCardsItem>('category', hubColumnLabels[1], 112, (skill) => renderCategoryTag(skill, hubTab !== 'favorited')),
        { ...hubColumns.scope<SkillWithCardsItem>((skill) => skill.visibility === 'PUBLIC'), header: hubColumnLabels[2] },
        { ...hubColumns.owner<SkillWithCardsItem>((skill) => ({
            id: skill.createdBy, avatarUrl: skill.createdByAvatarUrl,
            name: `${skillUploaderName(skill)}${isMineHubSkill(skill, user) ? '（你）' : ''}`,
        })), header: hubColumnLabels[3] },
        { ...hubColumns.version<SkillWithCardsItem>((skill) => skillVersionLabel(skill.version)), header: hubColumnLabels[4] },
        hubColumns.count<SkillWithCardsItem>('callCount', hubColumnLabels[5], (skill) => skill.callCount),
        { ...hubColumns.favorite<SkillWithCardsItem>({
            getCount: (skill) => skill.favoriteCount, isFavorited: (skill) => Boolean(skill.isFavorited), getName: skillDisplayName,
            isPending: (skill) => favoritePendingSkillIds.has(skill.skillId), onToggle: (skill) => { void toggleFavorite(skill); },
        }), header: hubColumnLabels[6] },
        hubColumns.updatedAt<SkillWithCardsItem>((skill) => timestampToMs(skillTimeValue(skill)) || undefined, hubColumnLabels[7]),
    ];

    const renderDiscovery = () => {
        const emptyLabel = searchDraft.trim()
            ? `未找到匹配「${searchDraft.trim()}」的 Skill`
            : hubTab === 'mine'
                ? '你还没有创建 Skill'
                : hubTab === 'favorited'
                    ? '暂无收藏 Skill'
                    : '暂无数据';

        return (
            <section className="flex min-h-0 min-w-0 flex-1 flex-col gap-3 overflow-hidden">
                <HubListHeader
                    tabs={[{ value: 'all', label: '全部' }, { value: 'mine', label: '我创建的' }, { value: 'favorited', label: '我收藏的' }]}
                    tab={hubTab}
                    onTabChange={(value) => setHubTab(value as HubTab)}
                    createLabel="新建Skill"
                    onCreate={() => onUploadOpenChange(true)}
                    searchValue={searchDraft}
                    onSearchChange={setSearchDraft}
                    searchPlaceholder="搜索 Skill"
                    filters={<>
                        <GateSelect
                            leftSection={<IconLayoutGrid size={14} stroke={2} aria-hidden />}
                            aria-label="使用场景"
                            size="xs"
                            className="!w-[160px] !shrink-0"
                            classNames={managementFilterSelectClassNames(tagFilters.length > 0)}
                            withinPortal
                            zIndex={1000}
                            value={tagFilters[0] ?? 'all'}
                            allowDeselect={false}
                            data={[{ value: 'all', label: '所有使用场景' }, ...SKILL_CATEGORY_SELECT_OPTIONS]}
                            onChange={(value: string | null) => setTagFilters(value && value !== 'all' ? [value as SkillCategory] : [])}
                        />
                        <GateSelect
                            leftSection={<IconStack2 size={14} stroke={2} aria-hidden />}
                            aria-label="级别"
                            size="xs"
                            className="!w-[160px] !shrink-0"
                            classNames={managementFilterSelectClassNames(levelFilters.length > 0)}
                            withinPortal
                            zIndex={1000}
                            value={levelFilters[0] ?? 'all'}
                            allowDeselect={false}
                            data={[{ value: 'all', label: '所有级别' }, ...CARD_VISIBILITY_OPTIONS]}
                            onChange={(value: string | null) => setLevelFilters(value && value !== 'all' ? [value as SkillVisibility] : [])}
                        />
                    </>}
                />
                <HubListTable<SkillWithCardsItem>
                    rows={hubList}
                    columns={skillHubColumns}
                    getRowId={(skill) => skill.skillId}
                    loading={skillsQuery.isLoading}
                    error={skillsQuery.error ? `Skill 加载失败：${(skillsQuery.error as Error).message}` : false}
                    onRetry={() => void skillsQuery.refetch()}
                    onRowClick={openSkill}
                    empty={<EmptyState label={emptyLabel} />}
                    entityUnit="个 Skill"
                    minTableWidth={1460}
                    resetKey={`${hubTab}|${searchDraft.trim()}|${tagFilters.join(',')}|${levelFilters.join(',')}`}
                />
            </section>
        );
    };

    const renderHistory = (skill: SkillWithCardsItem) => (
        <div className="w-full min-w-0" data-node-id="280:10257">
            {skill.changeLogs?.length ? (
                <div className="flex flex-col gap-2">
                    {skill.changeLogs.map((log, index) => {
                        const note = log.note?.trim() || '未填写说明';
                        return (
                            <article
                                key={`${log.version}-${log.createdAt}-${index}`}
                                className="flex h-[50px] w-full items-center gap-2 rounded-[8px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-4 py-3"
                                data-node-id={index === 0 ? '280:10247' : undefined}
                                title={`${skillVersionLabel(log.version)} · ${formatSkillHistoryTime(log.createdAt)} · ${note}`}
                            >
                                <div className="flex min-w-0 flex-1 items-center gap-2">
                                    <span className="shrink-0 text-[13px] font-medium leading-[17px] text-[var(--color-text-text-primary,#070808)]">
                                        {skillVersionLabel(log.version)}
                                    </span>
                                    <span className="min-w-0 truncate text-[12px] font-normal leading-4 text-[var(--color-text-text-secondary,#84888c)]">
                                        {formatSkillHubUpdatedAt(log.createdAt)}更新 · {note}
                                    </span>
                                </div>
                                {index === 0 ? (
                                    <span className="flex h-6 w-10 shrink-0 items-center justify-center rounded-full bg-[rgba(40,143,48,0.1)] px-2 text-[12px] font-medium leading-4 text-[#288f30]">
                                        当前
                                    </span>
                                ) : null}
                            </article>
                        );
                    })}
                </div>
            ) : (
                <EmptyState className="py-20" label="暂无版本记录" />
            )}
            {selectedSkillDetailQuery.data?.visibilityChangeLogs?.length ? (
                <section className="mt-10 border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] pt-6">
                    <h3 className="m-0 text-[14px] font-semibold">权限变更记录</h3>
                    <div className="mt-4 flex flex-col gap-3">
                        {selectedSkillDetailQuery.data.visibilityChangeLogs.map((log, index) => (
                            <div key={`${log.changedAt}-${index}`} className="flex items-center justify-between gap-4 rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-4 py-3 text-[13px]">
                                <span>{visibilityMeta[log.fromVisibility].label} → {visibilityMeta[log.toVisibility].label}</span>
                                <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{log.changedByName || log.changedBy || '系统管理员'} · {formatSkillHistoryTime(log.changedAt)}</span>
                            </div>
                        ))}
                    </div>
                </section>
            ) : null}
        </div>
    );

    const renderDetail = (skill: SkillWithCardsItem, close: () => void) => {
        const ownerName = skillUploaderName(skill);
        const displayVisibility = skill.visibility;
        const manageable = canManageSkill(skill, user);
        const overview = skillOverviewForDisplay(skill, selectedSkillDetailQuery.data?.overview);
        const suitableScenarios = overview.suitableScenarios;
        const unsuitableScenarios = overview.unsuitableScenarios;
        const requiredInputs = overview.requiredInputs;
        const expectedOutputs = overview.expectedOutputs;
        const capabilityVisuals = [
            { icon: <AimOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-cyan-bg)' },
            { icon: <AuditOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-green-bg)' },
            { icon: <ApartmentOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-olive-bg)' },
            { icon: <SafetyCertificateOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-pink-bg)' },
        ];
        const outcomeVisuals = [
            { icon: <RetweetOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-cyan-bg)' },
            { icon: <BookOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-green-bg)' },
            { icon: <ApartmentOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-olive-bg)' },
            { icon: <BranchesOutlinedIcon size="1em" stroke={1.5} aria-hidden />, tone: 'var(--tag-category-pink-bg)' },
        ];
        // 与 AgentHub 一致：只展示已生成的卡片，不再用占位卡片填满四格。
        const capabilityCards = (overview.capabilities ?? []).map((card, index) => ({ ...capabilityVisuals[index % capabilityVisuals.length], ...card }));
        const outcomeCards = (overview.outcomes ?? []).map((card, index) => ({ ...outcomeVisuals[index % outcomeVisuals.length], ...card }));
        const hasOverview = capabilityCards.length > 0 || outcomeCards.length > 0
            || suitableScenarios.length > 0 || unsuitableScenarios.length > 0
            || requiredInputs.length > 0 || expectedOutputs.length > 0;

        const renderUsageRecords = () => {
            const records = selectedSkillDetailQuery.data?.usageRecords ?? [];
            if (!records.length) return <EmptyState className="py-24" label="暂无使用记录" />;
            return (
                <div className="flex w-full min-w-0 flex-col items-start pb-8">
                    {records.map((record, index) => {
                        const userName = record.userName?.trim() || '当前用户';
                        const taskTitle = record.taskTitle?.trim() || record.taskId;
                        return (
                            <article key={`${record.taskId}-${record.createdAt}`} className="flex h-[34px] w-full items-start gap-2 rounded-[99px]">
                                <div className="flex h-[34px] w-[6px] shrink-0 flex-col items-center">
                                    <span className={cx('h-[14px] w-px shrink-0 bg-[var(--color-line-divider-short-divider,#c4c7ca)]', index === 0 && 'opacity-0')} />
                                    <span className="size-[6px] shrink-0 rounded-full bg-[var(--color-line-divider-short-divider,#c4c7ca)]" />
                                    <span className={cx('h-[14px] w-px shrink-0 bg-[var(--color-line-divider-short-divider,#c4c7ca)]', index === records.length - 1 && 'opacity-0')} />
                                </div>
                                <div className="flex h-[34px] min-w-0 flex-1 flex-col justify-center">
                                    <div className="flex h-[18px] min-w-0 items-center gap-2">
                                        <span className="flex min-w-0 max-w-[144px] shrink-0 items-center gap-1">
                                            <Avatar
                                                size={16}
                                                src={record.userAvatarUrl || undefined}
                                                className="shrink-0 !text-[8px]"
                                            >
                                                {!record.userAvatarUrl && userName.slice(0, 1).toUpperCase()}
                                            </Avatar>
                                            <span className="min-w-0 truncate text-[14px] font-normal leading-[18px] text-[var(--color-text-text-secondary,var(--app-text-muted))]" title={userName}>{userName}</span>
                                        </span>
                                        <span className="min-w-0 truncate text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]" title={taskTitle}>{taskTitle}</span>
                                        <time className="shrink-0 text-[12px] font-normal leading-4 text-[var(--color-text-text-secondary,var(--app-text-muted))]" dateTime={new Date(timestampToMs(record.createdAt)).toISOString()}>
                                            {formatSkillUsageTime(record.createdAt)}
                                        </time>
                                    </div>
                                </div>
                            </article>
                        );
                    })}
                </div>
            );
        };

        const renderOverview = () => (
            <>
                <HubDetailSection title="这个 Skill 是做什么的">
                    <p className="m-0 whitespace-pre-wrap text-[13px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">{overview.oneLineOverview}</p>
                </HubDetailSection>
                {!hasOverview ? <EmptyState className="py-20" label="暂无 AI 概览，更新版本后将根据 Skill 内容生成" /> : <>
                    {capabilityCards.length ? <HubDetailSection title="可以帮你完成">
                        <div className="grid grid-cols-4 gap-2">
                            {capabilityCards.map((card, index) => <SkillOverviewCapabilityCard key={`${index}-${card.title}`} {...card} />)}
                        </div>
                    </HubDetailSection> : null}
                    {outcomeCards.length ? <HubDetailSection title="预期效果">
                        <div className="grid grid-cols-4 gap-2">
                            {outcomeCards.map((card, index) => <SkillOverviewCapabilityCard key={`${index}-${card.title}`} {...card} />)}
                        </div>
                    </HubDetailSection> : null}
                    {suitableScenarios.length || unsuitableScenarios.length ? <HubDetailSection title="适用场景">
                        <div className="grid grid-cols-2 gap-3">
                            <SkillOverviewScenarioCard suitable lines={suitableScenarios} />
                            <SkillOverviewScenarioCard suitable={false} lines={unsuitableScenarios} />
                        </div>
                    </HubDetailSection> : null}
                    {requiredInputs.length || expectedOutputs.length ? <HubDetailSection title="使用前需要准备">
                        <div className="grid grid-cols-2 gap-3">
                            <SkillOverviewPreparationCard title="你需要提供" lines={requiredInputs} />
                            <SkillOverviewPreparationCard title="你会得到" lines={expectedOutputs} output />
                        </div>
                    </HubDetailSection> : null}
                </>}
            </>
        );

        const copySkillReference = () => {
            void copyText(skill.skillKey || skillDisplayName(skill)).then((ok) => showNotification(ok
                ? { type: 'success', message: '已复制 Skill 标识' }
                : { type: 'error', message: '复制失败，请重试' }));
        };

        const menuItems: HubDetailMenuItem[] = [
            ...(manageable ? [
                { key: 'edit-overview', label: '编辑 Skill 概览', icon: <IconPencil size={16} stroke={1.5} aria-hidden />, onClick: () => openSkillEditModal(skill, 'overview') },
                { key: 'update-version', label: '更新版本', icon: <IconUpload size={16} stroke={1.5} aria-hidden />, onClick: () => openSkillEditModal(skill, 'version') },
            ] : []),
            ...(displayVisibility !== 'PUBLIC' && isSkillVisibilityAdminUser(user) ? [{
                key: 'upgrade', label: '升级为组织级', icon: <IconArrowUp size={16} stroke={1.5} aria-hidden />,
                disabled: patchSkillVisibility.isPending, onClick: () => upgradeSkillVisibility(skill),
            }] : []),
            ...(canDeleteSkill(skill, user) ? [{
                key: 'delete',
                label: <span className="text-[var(--color-text-text-error,var(--app-danger))]">删除 Skill</span>,
                icon: <IconTrash size={16} stroke={1.5} className="text-[var(--color-text-text-error,var(--app-danger))]" aria-hidden />,
                disabled: deleteSkill.isPending,
                onClick: () => setDeleteTarget(skill),
            }] : []),
        ];
        const updatedAt = skill.updatedAt || skill.createdAt;

        return (
            <HubDetailFrame nodeId="skill-hub-detail">
                <HubDetailHeader
                    title={skillDisplayName(skill)}
                    meta={<>
                        {/* 标识与名称不同才单独展示，避免重复。 */}
                        {skill.skillKey && skill.skillKey !== skillDisplayName(skill) ? <DetailNumberCopy value={skill.skillKey} label="Skill 标识" /> : null}
                        <Tag variant="status" tone="muted" className="hub-detail-meta-tag">{skillVersionLabel(skill.version)}</Tag>
                        <HubCategoryTag tone={skillCategoryTone[skillPrimaryTag(skill) as SkillCategory]} label={skillPrimaryTag(skill)} />
                        <HubScopeTag organization={displayVisibility === 'PUBLIC'} />
                        <time>{formatSkillHubUpdatedAt(updatedAt)}更新</time>
                    </>}
                    tools={<>
                        <GateButton type="secondary" size="xs" radius={99} className={HUB_DETAIL_TOOL_BUTTON_CLASS}
                            leftSection={skill.isFavorited ? <StarFilledIcon size={14} className="text-[var(--color-function-star)]" aria-hidden /> : <StarOutlinedIcon size={14} stroke={1.5} aria-hidden />}
                            loading={favoritePendingSkillIds.has(skill.skillId)} onClick={() => void toggleFavorite(skill)}>
                            {skill.isFavorited ? '已收藏' : '收藏'}
                        </GateButton>
                        <GateButton type="primary" size="xs" radius={99} className={HUB_DETAIL_TOOL_BUTTON_CLASS} onClick={() => openUseInTaskDialog(skill)}>在任务中使用</GateButton>
                    </>}
                    actions={{
                        copy: { label: '复制 Skill 标识', onClick: copySkillReference },
                        fullscreen: { expanded: detailExpanded, onToggle: () => setDetailExpanded((expanded) => !expanded) },
                        more: menuItems.length ? { items: menuItems } : undefined,
                        close: { label: '关闭 Skill 详情', onClick: close },
                    }}
                />
                <HubDetailColumns
                    tabs={{
                        items: [{ value: 'overview', label: '概览' }, { value: 'history', label: '版本说明' }, { value: 'usage', label: '使用记录' }],
                        value: detailTab,
                        onChange: (value) => {
                            setDetailTab(value as DetailTab);
                            if (value === 'usage') void selectedSkillDetailQuery.refetch();
                        },
                    }}
                    propertiesLabel="Skill 属性"
                    properties={<>
                        <HubDetailPropertyGroup title="属性">
                            <HubDetailPropertyRow label="版本">{skillVersionLabel(skill.version)}</HubDetailPropertyRow>
                            <HubDetailPropertyRow label="分类">{skillPrimaryTag(skill)}</HubDetailPropertyRow>
                            <HubDetailPropertyRow label="级别">{visibilityMeta[displayVisibility]?.label ?? '-'}</HubDetailPropertyRow>
                            <HubDetailPropertyRow label="发布人"><HubDetailPerson name={ownerName} avatarUrl={skill.createdByAvatarUrl} /></HubDetailPropertyRow>
                            <HubDetailPropertyRow label="更新时间">{updatedAt ? formatSkillHistoryTime(updatedAt).slice(0, 16) : '-'}</HubDetailPropertyRow>
                        </HubDetailPropertyGroup>
                        <HubDetailPropertyGroup title="使用情况">
                            <HubDetailPropertyRow label="累计调用">{skill.callCount ?? 0}</HubDetailPropertyRow>
                            <HubDetailPropertyRow label="收藏人数">{skill.favoriteCount ?? 0}</HubDetailPropertyRow>
                        </HubDetailPropertyGroup>
                    </>}
                >
                    {detailTab === 'overview' ? renderOverview() : null}
                    {detailTab === 'history' ? <div>{renderHistory(skill)}</div> : null}
                    {detailTab === 'usage' ? renderUsageRecords() : null}
                </HubDetailColumns>
            </HubDetailFrame>
        );
    };

    return (
        <>
            {/* 页面外壳由本组件提供，以便页头与列表区的空白点击都能关闭详情。 */}
            <div className={styles.surface} onClick={handleBodyClick}>
                <PageHeader
                    variant="management"
                    showIcon={false}
                    title="SkillHub"
                    className={styles.header}
                    titleClassName="shrink-0"
                />
                <main className={`flex flex-col overflow-hidden ${styles.body}`}>
                    {renderDiscovery()}
                </main>
            </div>

            {/* 尺寸、拖拽与关闭方式对齐需求详情：不遮罩背景，点击列表空白处关闭（见 SkillHub 页面容器）。 */}
            <RightDrawer open={detailDrawerOpen} onOpenChange={handleDetailDrawerOpenChange} width={detailExpanded ? 'calc(100vw - 20px)' : REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} resize={{ storageKey: 'skill-detail', minWidth: REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, disabled: detailExpanded }} animateResize withOverlay={false} closeOnClickOutside={false} dataNodeId="267:9354" zIndex={100} removeScrollLock={Boolean(editTarget || useInTaskSkill)}>
                {({ close }) => selected ? renderDetail(selected, close) : (
                    <div className="flex h-full items-center justify-center bg-[var(--color-bg-primary,var(--app-surface))] text-[14px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                        Skill 不存在或已被删除
                    </div>
                )}
            </RightDrawer>

            <UploadSkillModal open={uploadOpen} onCancel={() => onUploadOpenChange(false)} onCreate={handleCreate} />

            <UseSkillInTaskDialog
                open={Boolean(useInTaskSkill)}
                skill={useInTaskSkill}
                onOpenChange={(open) => {
                    if (!open) {
                        ignoreNextDetailDrawerCloseRef.current = false;
                        setUseInTaskSkill(null);
                    }
                }}
                onEnterTask={enterTaskWithSkill}
            />

            {editTarget && (
                <SkillUpdateModal
                    open={Boolean(editTarget)}
                    skill={editTarget}
                    canEdit={canManageSkill(editTarget, user)}
                    mode={editMode}
                    onCancel={() => {
                        ignoreNextDetailDrawerCloseRef.current = false;
                        setEditTarget(null);
                    }}
                    onSave={handleEdit}
                />
            )}

            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open) setDeleteTarget(null);
                }}
                title="删除Skill"
                description={deleteTarget ? `确认删除${skillDisplayName(deleteTarget)}？` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={deleteSkill.isPending}
                onConfirm={handleDelete}
                dataNodeId="304:12861"
            />
        </>
    );
}

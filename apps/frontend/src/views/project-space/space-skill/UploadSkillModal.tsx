import stepUploadIcon from '@/assets/hub/step-upload.svg';
import stepInfoIcon from '@/assets/hub/step-info.svg';
import stepInfoActiveIcon from '@/assets/hub/step-info-active.svg';
import stepOverviewIcon from '@/assets/hub/step-overview.svg';
import stepOverviewActiveIcon from '@/assets/hub/step-overview-active.svg';
import stepPublishIcon from '@/assets/hub/step-publish.svg';
import stepPublishActiveIcon from '@/assets/hub/step-publish-active.svg';
import { HubPublishLevelHint } from '@/components/HubPublishLevelHint';
import { IconPaperclip as Paperclip, IconX as X } from '@/ui/icons';
import scenarioListCloseIcon from '@/assets/hub/scenario-list-close.svg';
import scenarioListCheckIcon from '@/assets/hub/scenario-list-check.svg';
import suitableScenarioIcon from '@/assets/hub/scenario-suitable.svg';
import unsuitableScenarioIcon from '@/assets/hub/scenario-unsuitable.svg';
import { IconTarget as AimOutlinedIcon, IconHierarchy as ApartmentOutlinedIcon, IconClipboardCheck as AuditOutlinedIcon, IconBook as BookOutlinedIcon, IconGitBranch as BranchesOutlinedIcon, IconRepeat as RetweetOutlinedIcon, IconShieldCheck as SafetyCertificateOutlinedIcon, IconUser as UserOutlinedIcon } from '@/ui/icons';
import { Avatar, Button, Input, Select, Textarea, showNotification } from '@gate/gate-ui';
import JSZip from 'jszip';
import { useCallback, useRef, useState, type ChangeEvent, type DragEvent, type KeyboardEvent, type ReactNode } from 'react';
import { Dialog } from '@/ui';
import { FileUploadIllustration } from '@/ui/FileUpload';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { stableSkillKey } from './skillKey';
import { DEFAULT_SKILL_CATEGORY, SKILL_CATEGORY_SELECT_OPTIONS, type SkillCategory } from './skillCategory';
import {
    collectSkillUploadDroppedFiles,
    getSkillUploadRelativePath,
    isZipSkillUploadFile,
    resolveSkillDropUploadMode,
    skillUploadDisplayName,
} from './skillUploadDrop';
import { DEFAULT_SKILL_VERSION, isSkillVersionInputValid, normalizeSkillVersion } from './skillVersion';
import { parseSingleZip, parseSingleMarkdown, resolveUploadedSkillKey, resolveUploadedSkillName, validateUploadedSkillContent } from './skillCreateUpload';
import type { SkillOverview, SkillOverviewCard, SkillVisibility } from '@/api/spaceSkillApi';
import { analyzeGlobalSkillContent } from '@/api/spaceSkillApi';
import type { ParsedUploadItem } from './types';
import {
    buildAISuggestedOverviewForm,
    buildParsedSkillOverviewForm,
} from './skillOverviewDraft';
import { parseSkillOverviewPreparationItem } from './skillOverviewPreparation';

const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;
const STEP_LABELS = ['上传文档', '填写信息', '生成概览', '确认发布'] as const;
type AIAnalysisStatus = 'idle' | 'loading' | 'ready' | 'error';

function normalizeZipPath(path: string) {
    return path.replace(/\\/g, '/').replace(/^\/+|\/+$/g, '');
}

function isIgnoredZipPath(path: string) {
    return path.split('/').some((part) => {
        const normalized = part.trim().toLowerCase();
        return normalized === '' || normalized === '__macosx' || normalized === '.ds_store' || normalized.startsWith('._');
    });
}

function assertUploadSize(files: File[]) {
    const total = files.reduce((size, file) => size + file.size, 0);
    if (total > MAX_UPLOAD_BYTES) throw new Error('单个上传内容不能超过 20 MB');
}

function fileRelativePath(file: File) {
    return getSkillUploadRelativePath(file);
}


async function parseSingleFolder(files: File[]): Promise<ParsedUploadItem> {
    assertUploadSize(files);
    const validFiles = files.filter((file) => {
        const relative = fileRelativePath(file);
        return relative && !relative.includes('../') && !isIgnoredZipPath(relative);
    });
    const skillFiles = validFiles
        .filter((file) => fileRelativePath(file).split('/').pop()?.toLowerCase() === 'skill.md')
        .sort((a, b) => fileRelativePath(a).localeCompare(fileRelativePath(b)));
    if (skillFiles.length === 0) throw new Error('文件夹中未找到 SKILL.md');
    if (skillFiles.length > 1) throw new Error('新建 Skill 仅支持单个 Skill，请选择只包含一个 SKILL.md 的文件夹');

    const rootDir = fileRelativePath(validFiles[0]).split('/').filter(Boolean)[0] || 'skill';
    const zip = new JSZip();
    for (const file of validFiles) zip.file(fileRelativePath(file), file);
    const zipBlob = await zip.generateAsync({ type: 'blob' });
    const zipFile = new File([zipBlob], `${rootDir}.zip`, { type: 'application/zip' });
    const skillFile = skillFiles[0];
    const skillPath = normalizeZipPath(fileRelativePath(skillFile));
    const skillContent = await skillFile.text();
    const meta = validateUploadedSkillContent(skillContent);
    const skillDir = skillPath.split('/').slice(0, -1).join('/') || rootDir;
    const folderName = skillDir.split('/').filter(Boolean).pop() || meta.name || rootDir;
    return {
        id: `folder-${rootDir}-${skillPath}`,
        folderName,
        files: [zipFile],
        rootDir,
        skillDir,
        skillPath,
        uploadMode: 'folder',
        sourceZipFile: zipFile,
        parsedSkillKey: meta.skillKey,
        parsedName: meta.name || folderName,
        parsedDescription: meta.description || '',
        skillContent,
    };
}

export interface SkillCreateValues {
    skillKey: string;
    name: string;
    description: string;
    version: string;
    category: SkillCategory;
    visibility: SkillVisibility;
    overview: SkillOverview;
}

export interface UploadSkillModalProps {
    open: boolean;
    onCancel: () => void;
    onCreate: (item: ParsedUploadItem, values: SkillCreateValues) => Promise<void>;
}

function StepIcon({ index, completed, current }: { index: number; completed: boolean; current: boolean }) {
    if (completed) return <span className="flex size-[28px] shrink-0 items-center justify-center rounded-full bg-[#0B98F0] text-white"><svg className="size-[16px]" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="m3.2 8.1 3 3.1 6.6-6.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" /></svg></span>;
    const icons = current
        ? [stepUploadIcon, stepInfoActiveIcon, stepOverviewActiveIcon, stepPublishActiveIcon]
        : [stepUploadIcon, stepInfoIcon, stepOverviewIcon, stepPublishIcon];
    return <img src={icons[index]} alt="" width={28} height={28} className="block size-[28px] shrink-0" />;
}

function CreateStepper({ step }: { step: number }) {
    return (
        <div className="flex h-[32px] w-full items-center gap-[4px]" aria-label={`创建进度：${STEP_LABELS[step]}`}>
            {STEP_LABELS.map((label, index) => (
                <div key={label} className="contents">
                    <div className="flex h-[32px] w-[95px] shrink-0 box-border items-center gap-[6px] rounded-full border border-solid border-[#ECEDED] bg-white py-[1px] pl-[1px] pr-[10px]">
                        <StepIcon index={index} completed={index < step} current={index === step} />
                        <span className="whitespace-nowrap text-[12px] font-normal leading-[15px] text-black">{label}</span>
                    </div>
                    {index < STEP_LABELS.length - 1 ? <span className={`h-0 w-[40px] min-w-0 flex-1 ${index < step ? 'border-0 border-t border-solid border-[#0B98F0]' : 'border-0 border-t border-dashed border-[#ECEDED]'}`} /> : null}
                </div>
            ))}
        </div>
    );
}

function FieldLabel({ children }: { children: ReactNode }) {
    return <label className="text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">{children}</label>;
}

const inputClassNames = {
    wrapper: '!w-full',
    input: '!h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,var(--app-surface-alt))] !px-2 !text-[14px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))] placeholder:!text-[var(--color-text-text-tertiary,#a0a3a7)]',
};

function splitLines(value: string) {
    return value.split(/\n+/).map((line) => line.trim()).filter(Boolean);
}

function CapabilityCard({ tint, icon, title, text, placeholderStatus = 'idle' }: { tint: string; icon?: ReactNode; title: string; text: string; placeholderStatus?: AIAnalysisStatus }) {
    const placeholder = placeholderStatus === 'loading' ? (
        <div className="flex w-full animate-pulse flex-col items-center" aria-label="AI 正在生成">
            <span className="size-8 rounded-md bg-[var(--color-bg-fill-tertiary,#eef0f2)]" />
            <span className="mt-3 h-[14px] w-20 rounded bg-[var(--color-bg-fill-tertiary,#eef0f2)]" />
            <span className="mt-2 h-3 w-full rounded bg-[var(--color-bg-fill-quaternary,#f5f6f7)]" />
            <span className="mt-1 h-3 w-3/4 rounded bg-[var(--color-bg-fill-quaternary,#f5f6f7)]" />
        </div>
    ) : placeholderStatus === 'ready' ? (
        <div className="flex flex-col items-center text-[#7657ff]">
            <span className="flex size-8 items-center justify-center rounded-md bg-[#f0edff] text-[12px] font-semibold">AÏ</span>
            <strong className="mt-3 text-[13px] leading-[17px]">AI 建议已生成</strong>
            <span className="mt-1 text-[12px] leading-4 text-[#9a89e8]">点击上方“填入 AI 建议”</span>
        </div>
    ) : placeholderStatus === 'error' ? (
        <div className="flex flex-col items-center text-[var(--color-text-text-tertiary,#a0a3a7)]">
            <span className="flex size-8 items-center justify-center rounded-md bg-[var(--color-bg-fill-quaternary,#f5f6f7)] text-[16px]">!</span>
            <strong className="mt-3 text-[13px] leading-[17px]">暂未生成</strong>
            <span className="mt-1 text-[12px] leading-4">可在上方重新生成</span>
        </div>
    ) : (
        <div className="flex flex-col items-center text-[var(--color-text-text-tertiary,#a0a3a7)]">
            <span className="flex size-8 items-center justify-center rounded-md bg-[var(--color-bg-fill-quaternary,#f5f6f7)] text-[12px] font-semibold">AÏ</span>
            <span className="mt-3 text-[12px] leading-4">暂无生成内容</span>
        </div>
    );
    return (
        <div className={`flex min-h-[139px] flex-col items-center justify-start rounded-lg border px-3 py-4 text-center ${title || text ? 'border-solid border-[var(--color-line-border-subtle,#e7e8e9)]' : 'border-dashed border-[#ddd7fa] bg-gradient-to-b from-[#fbfaff] to-white'}`}>
            {title || text ? <>
                <span className="flex size-8 shrink-0 items-center justify-center rounded-md text-[16px]" style={{ background: tint }}>{icon}</span>
                <strong className="mt-3 text-[13px] font-semibold leading-[17px] text-[var(--color-text-text-primary,#070808)]">{title}</strong>
                <span className="mt-1 text-[12px] leading-4 text-[var(--color-text-text-tertiary,#a0a3a7)]">{text}</span>
            </> : placeholder}
        </div>
    );
}

const capabilityCardVisuals = [
    { tint: '#e3f5ff', icon: <AimOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
    { tint: '#e5f7e7', icon: <AuditOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
    { tint: '#eff5ce', icon: <BranchesOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
    { tint: '#fde3f1', icon: <SafetyCertificateOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
];

const outcomeCardVisuals = [
    { tint: '#e3f5ff', icon: <RetweetOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
    { tint: '#e5f7e7', icon: <BookOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
    { tint: '#eff5ce', icon: <ApartmentOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
    { tint: '#fde3f1', icon: <UserOutlinedIcon size="1em" stroke={1.5} aria-hidden /> },
];

function renderOverviewCards(items: SkillOverviewCard[], visuals: typeof capabilityCardVisuals, placeholderStatus: AIAnalysisStatus) {
    return visuals.map((visual, index) => {
        const item = items[index];
        return <CapabilityCard key={`${index}-${item?.title || 'empty'}`} {...visual} title={item?.title || ''} text={item?.description || ''} placeholderStatus={placeholderStatus} />;
    });
}

function ScenarioCard({ suitable, lines }: { suitable: boolean; lines: string[] }) {
    return (
        <div className="flex h-[208px] w-full min-w-0 flex-col items-center rounded-xl border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-5 py-4">
            <img src={suitable ? suitableScenarioIcon : unsuitableScenarioIcon} alt="" width={32} height={32} className="block size-[32px] shrink-0" />
            <strong className="mt-3 text-[13px] font-medium leading-[17px]">{suitable ? '适合使用' : '不适合使用'}</strong>
            <div className="mt-3 flex w-fit max-w-full self-center flex-col items-start gap-2 text-left text-[12px] leading-4 text-[var(--color-text-text-secondary,#84888c)]" style={{ alignSelf: 'center', textAlign: 'left' }}>
                {lines.map((line) => <span key={line} className="flex w-full items-start gap-2"><span className="shrink-0" aria-hidden>{suitable ? <img src={scenarioListCheckIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" /> : <img src={scenarioListCloseIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" />}</span><span className="break-words" title={line}>{line}</span></span>)}
            </div>
        </div>
    );
}

function PreparationPreviewCard({ title, lines, output = false }: { title: string; lines: string[]; output?: boolean }) {
    const fallbackLabels = output ? ['工作结果', '依据说明', '风险提示', '待确认项'] : ['必需', '必需', '建议'];
    return <div className="min-h-[231px] w-full min-w-0 rounded-xl border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] p-4">
        <strong className="block text-[13px] font-medium leading-[17px]">{title}</strong>
        <div className="mt-3 flex flex-col gap-2 text-[12px] leading-4">
            {lines.map((line, index) => {
                const item = parseSkillOverviewPreparationItem(line, fallbackLabels[index] || (output ? '结果' : '建议'));
                return <div className="min-w-0" key={`${index}-${line}`}><b className="font-medium"><img src={scenarioListCheckIcon} alt="" width={13} height={13} className="mr-[3px] inline-block size-[13px] align-middle" />{item.title}</b>{item.description ? <div className="ml-4 mt-1 break-words text-[#84888c]" title={item.description}>{item.description}</div> : null}</div>;
            })}
        </div>
    </div>;
}

export function UploadSkillModal({ open, onCancel, onCreate }: UploadSkillModalProps) {
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const aiAnalysisRequestRef = useRef(0);
    const currentUser = useCurrentUserStore((state) => state.user);
    const [step, setStep] = useState(0);
    const [item, setItem] = useState<ParsedUploadItem | null>(null);
    const [attachment, setAttachment] = useState<{ name: string; error?: string } | null>(null);
    const [skillKey, setSkillKey] = useState('');
    const [name, setName] = useState('');
    const [version, setVersion] = useState(DEFAULT_SKILL_VERSION);
    const [description, setDescription] = useState('');
    const [category, setCategory] = useState<SkillCategory>(DEFAULT_SKILL_CATEGORY);
    const visibility: SkillVisibility = 'PRIVATE';
    const [overview, setOverview] = useState('');
    const [capabilities, setCapabilities] = useState<SkillOverviewCard[]>([]);
    const [outcomes, setOutcomes] = useState<SkillOverviewCard[]>([]);
    const [suitable, setSuitable] = useState('');
    const [unsuitable, setUnsuitable] = useState('');
    const [requiredInput, setRequiredInput] = useState('');
    const [expectedOutput, setExpectedOutput] = useState('');
    const [aiAnalysisStatus, setAIAnalysisStatus] = useState<AIAnalysisStatus>('idle');
    const [aiSuggestion, setAISuggestion] = useState<SkillOverview | null>(null);
    const [aiSuggestionApplied, setAISuggestionApplied] = useState(false);
    const [parsing, setParsing] = useState(false);
    const [publishing, setPublishing] = useState(false);

    const reset = useCallback(() => {
        aiAnalysisRequestRef.current += 1;
        setStep(0);
        setItem(null);
        setAttachment(null);
        setSkillKey('');
        setName('');
        setVersion(DEFAULT_SKILL_VERSION);
        setDescription('');
        setCategory(DEFAULT_SKILL_CATEGORY);
        setOverview('');
        setCapabilities([]);
        setOutcomes([]);
        setSuitable('');
        setUnsuitable('');
        setRequiredInput('');
        setExpectedOutput('');
        setAIAnalysisStatus('idle');
        setAISuggestion(null);
        setAISuggestionApplied(false);
    }, []);

    const startAIAnalysis = (nextItem: ParsedUploadItem, nextName: string, nextDescription: string) => {
        const content = nextItem.skillContent?.trim();
        if (!content) {
            setAIAnalysisStatus('error');
            return;
        }
        const requestId = ++aiAnalysisRequestRef.current;
        setAIAnalysisStatus('loading');
        setAISuggestion(null);
        setAISuggestionApplied(false);
        void analyzeGlobalSkillContent({ name: nextName, description: nextDescription, content })
            .then((analysis) => {
                if (requestId !== aiAnalysisRequestRef.current) return;
                setAISuggestion(analysis.overview);
                setCapabilities(analysis.overview.capabilities ?? []);
                setOutcomes(analysis.overview.outcomes ?? []);
                setAIAnalysisStatus('ready');
            })
            .catch(() => {
                if (requestId !== aiAnalysisRequestRef.current) return;
                setAIAnalysisStatus('error');
            });
    };

    const applyItem = (nextItem: ParsedUploadItem) => {
        const nextSkillKey = resolveUploadedSkillKey(nextItem);
        const nextName = resolveUploadedSkillName(nextItem, nextSkillKey);
        const nextDescription = nextItem.parsedDescription || '';
        const parsedOverview = buildParsedSkillOverviewForm(nextDescription);
        setItem(nextItem);
        setAttachment({ name: skillUploadDisplayName({ mode: nextItem.uploadMode, fileName: nextItem.files[0]?.name, folderName: nextItem.folderName, rootDir: nextItem.rootDir }) });
        setSkillKey(nextSkillKey);
        setName(nextName);
        setDescription(nextDescription);
        setOverview(parsedOverview.oneLineOverview);
        setCapabilities(parsedOverview.capabilities);
        setOutcomes(parsedOverview.outcomes);
        setSuitable(parsedOverview.suitableScenarios);
        setUnsuitable(parsedOverview.unsuitableScenarios);
        setRequiredInput(parsedOverview.requiredInputs);
        setExpectedOutput(parsedOverview.expectedOutputs);
        startAIAnalysis(nextItem, nextName, nextDescription);
    };

    const applyAIOverviewSuggestion = () => {
        if (!aiSuggestion) return;
        const suggestedOverview = buildAISuggestedOverviewForm(overview, aiSuggestion);
        setOverview(suggestedOverview.oneLineOverview);
        setCapabilities(suggestedOverview.capabilities);
        setOutcomes(suggestedOverview.outcomes);
        setSuitable(suggestedOverview.suitableScenarios);
        setUnsuitable(suggestedOverview.unsuitableScenarios);
        setRequiredInput(suggestedOverview.requiredInputs);
        setExpectedOutput(suggestedOverview.expectedOutputs);
        setAISuggestionApplied(true);
        showNotification({ type: 'success', message: '已填入 AI Skill 概览建议' });
    };

    const retryAIAnalysis = () => {
        if (!item) return;
        startAIAnalysis(item, name.trim(), description.trim());
    };

    const handleClose = () => {
        if (parsing || publishing) return;
        reset();
        onCancel();
    };

    const parseUpload = async (files: File[]) => {
        if (files.length === 0 || parsing || publishing) return;
        setAttachment({ name: files[0].name });
        aiAnalysisRequestRef.current += 1;
        setAIAnalysisStatus('idle');
        setAISuggestion(null);
        setAISuggestionApplied(false);
        setItem(null);
        setParsing(true);
        try {
            if (files.length === 1 && files[0].name.toLowerCase().endsWith('.md')) applyItem(await parseSingleMarkdown(files[0]));
            else if (files.length === 1 && isZipSkillUploadFile(files[0])) applyItem(await parseSingleZip(files[0]));
            else {
                const mode = resolveSkillDropUploadMode(files);
                if (!mode) throw new Error('请上传 SKILL.md 或 Skill 压缩包');
                applyItem(await parseSingleFolder(files));
            }
        } catch (error) {
            const message = error instanceof Error ? error.message : '文件解析失败';
            setAttachment({ name: files[0].name, error: message });
            showNotification({ type: 'error', message });
        } finally {
            setParsing(false);
        }
    };

    const handleFileChange = (event: ChangeEvent<HTMLInputElement>) => {
        void parseUpload(Array.from(event.target.files ?? []));
        event.target.value = '';
    };

    const handleDragOver = (event: DragEvent<HTMLDivElement>) => {
        event.preventDefault();
        event.stopPropagation();
        event.dataTransfer.dropEffect = 'copy';
    };

    const handleDrop = async (event: DragEvent<HTMLDivElement>) => {
        event.preventDefault();
        event.stopPropagation();
        if (parsing || publishing) return;
        await parseUpload(await collectSkillUploadDroppedFiles(event.dataTransfer));
    };

    const openFilePicker = () => {
        if (!parsing && !publishing) fileInputRef.current?.click();
    };

    const handleUploadKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            openFilePicker();
        }
    };

    const validateVersion = () => {
        if (!version.trim()) {
            showNotification({ type: 'warning', message: '请输入版本号' });
            return false;
        }
        if (!isSkillVersionInputValid(version)) {
            showNotification({ type: 'warning', message: '版本号格式应为 v1.0（两段数字，每段最多两位）' });
            return false;
        }
        return true;
    };

    const goNext = () => {
        if (step === 0 && !item) {
            showNotification({ type: 'warning', message: '请先上传 SKILL.md 或 Skill 压缩包' });
            return;
        }
        if (step === 1 && !name.trim()) {
            showNotification({ type: 'warning', message: '请输入名称' });
            return;
        }
        if (step === 1 && !validateVersion()) return;
        if (step === 2 && !overview.trim()) {
            showNotification({ type: 'warning', message: '请补充一句话概览' });
            return;
        }
        setStep((current) => Math.min(3, current + 1));
    };

    const handleCreate = async () => {
        if (!item || !validateVersion()) return;
        const nextSkillKey = stableSkillKey(skillKey);
        const nextName = name.trim();
        const nextDescription = (overview || description).trim();
        if (!nextSkillKey || !nextName || !nextDescription) {
            showNotification({ type: 'warning', message: '请补全 Skill 信息' });
            return;
        }
        setPublishing(true);
        try {
            await onCreate(item, {
                skillKey: nextSkillKey,
                name: nextName,
                description: nextDescription,
                version: normalizeSkillVersion(version),
                category,
                visibility,
                overview: {
                    oneLineOverview: nextDescription,
                    capabilities,
                    outcomes,
                    suitableScenarios: splitLines(suitable),
                    unsuitableScenarios: splitLines(unsuitable),
                    requiredInputs: splitLines(requiredInput),
                    expectedOutputs: splitLines(expectedOutput),
                },
            });
            reset();
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '创建失败' });
        } finally {
            setPublishing(false);
        }
    };

    const authorName = currentUser?.username || '当前用户';
    const levelLabel = '个人级';
    const modalHeight = step === 0 ? (attachment ? 436 : 388) : step === 1 ? 480 : step === 2 ? 660 : 1314;

    const renderUpload = () => (
        <div className="px-[32px] pt-2">
            <CreateStepper step={step} />
            <div className="mt-[28px]">
                <div role="button" tabIndex={0} aria-label="上传 SKILL.md 或 Skill 压缩包" className="flex h-[144px] cursor-pointer flex-col items-center rounded-lg border-0 bg-[var(--color-cmpt-input,#F5F6F7)] pt-[16px] outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-brand-primary-normal,#18a0fb)]" onClick={openFilePicker} onKeyDown={handleUploadKeyDown} onDragOver={handleDragOver} onDrop={(event) => void handleDrop(event)}>
                    {parsing ? <span className="mt-7 size-6 animate-spin rounded-full border-2 border-[#dfe0e2] border-t-[#18a0fb]" /> : <FileUploadIllustration />}
                    <div className="mt-[16px] text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,#070808)]">{parsing ? '正在解析文件...' : '点击上传 SKILL.md 或 Skill 压缩包'}</div>
                    {!parsing ? <div className="mt-[8px] text-[12px] leading-[18px] text-[var(--color-text-text-secondary,#84888C)]">支持 .md、.zip，单个文件不超过 20 MB</div> : null}
                </div>
                {attachment ? <ul className="m-0 mt-[12px] list-none p-0">
                    <li aria-invalid={Boolean(attachment.error)} title={attachment.error} className={`flex h-[28px] items-center gap-[8px] rounded-full border border-solid px-[12px] text-[12px] text-[var(--color-text-text-secondary,#84888C)] ${attachment.error ? 'border-[var(--color-function-error,#FF3333)]' : 'border-[var(--color-line-border-subtle,#ECEDED)]'}`}>
                        <Paperclip size={13} className="shrink-0" aria-hidden="true" />
                        <span className="min-w-0 flex-1 truncate">{attachment.name}</span>
                        <button type="button" aria-label={`移除 ${attachment.name}`} disabled={parsing || publishing} onClick={reset} className="flex size-[20px] shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-inherit disabled:cursor-not-allowed"><X size={14} aria-hidden="true" /></button>
                    </li>
                </ul> : null}
            </div>
        </div>
    );

    const renderBasics = () => (
        <div className="px-[32px] pt-2">
            <CreateStepper step={step} />
            <div className="mt-7 flex flex-col gap-[22px]">
                <div className="flex flex-col gap-1"><FieldLabel>名称</FieldLabel><Input type="primary" size="md" value={name} onChange={(event) => setName(event.currentTarget.value)} classNames={inputClassNames} /></div>
                <div className="grid grid-cols-2 gap-6">
                    <div className="flex flex-col gap-1"><FieldLabel>版本号</FieldLabel><Input type="primary" size="md" aria-label="版本号" value={version} onChange={(event) => setVersion(event.currentTarget.value)} classNames={inputClassNames} /></div>
                    <div className="flex flex-col gap-1"><FieldLabel>使用场景</FieldLabel><Select data={SKILL_CATEGORY_SELECT_OPTIONS} value={category} onChange={(value: string | null) => setCategory((value as SkillCategory | null) ?? DEFAULT_SKILL_CATEGORY)} classNames={inputClassNames} /></div>
                </div>
                <div className="grid grid-cols-2 gap-5">
                    <div className="flex flex-col gap-1"><FieldLabel>发布人</FieldLabel><div className="flex h-10 items-center gap-2 rounded-md bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-2 text-[14px] font-medium"><Avatar size={24} src={currentUser?.avatarUrl} name={authorName} /><span className="truncate">{authorName}</span></div></div>
                    <div className="flex flex-col gap-1"><FieldLabel>发布级别 <HubPublishLevelHint /></FieldLabel><div className="flex h-10 items-center rounded-md bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-3 text-[14px] font-medium text-[var(--color-text-text-tertiary,#A0A3A7)]">个人级</div></div>
                </div>
            </div>
        </div>
    );

    const overviewTextarea = (label: string, value: string, onChange: (value: string) => void, full = false) => {
        const placeholder = full
            ? '从 SKILL.md 的 description 解析，可手动填写'
            : ['需要提供', '预期得到'].includes(label)
                ? '每行一项，格式：标题｜说明\n等待 AI 建议，也可手动填写'
                : '等待 AI 建议，也可手动填写';
        return <div className={`flex flex-col gap-1 ${full ? 'col-span-2' : ''}`}><FieldLabel>{label}</FieldLabel><Textarea value={value} placeholder={placeholder} onChange={(event) => onChange(event.currentTarget.value)} resize="none" className="w-full" styles={{ input: { height: 108, minHeight: 108, borderRadius: 8, borderColor: 'var(--color-line-border-subtle,#dfe0e2)', fontSize: 14, fontWeight: 500, lineHeight: 1.4, padding: 12 } }} /></div>;
    };

    const renderAIAnalysisStatus = () => {
        if (aiAnalysisStatus === 'loading') {
            return <div className="flex h-9 w-full items-center gap-3 rounded-md border border-[#f2f3f4] px-[10px] py-2">
                <span className="bg-gradient-to-br from-[#0068ff] via-[#7a3ffb] to-[#fe8557] bg-clip-text text-[16px] font-semibold leading-4 text-transparent">AI</span>
                <span className="bg-[linear-gradient(89.96deg,#c4c7ca_0.03%,#000_19.39%)] bg-clip-text text-[12px] leading-4 text-transparent">AI 分析中...</span>
            </div>;
        }
        if (aiAnalysisStatus === 'ready') {
            return <><span className="font-semibold">AÏ</span><span className="flex-1">AI 已根据 Skill 内容生成概览建议</span><button type="button" className="border-0 bg-transparent p-0 text-[12px] font-semibold text-[#6548ff] hover:underline" onClick={applyAIOverviewSuggestion}>{aiSuggestionApplied ? '重新填入 AI 建议' : '填入 AI 建议'}</button></>;
        }
        if (aiAnalysisStatus === 'error') {
            return <div className="flex h-9 w-full items-center gap-3 rounded-md border border-[#ff4d4f] px-[10px] py-2 text-[12px] leading-4 text-[#ff4d4f]">
                <span className="bg-gradient-to-br from-[#0068ff] via-[#7a3ffb] to-[#fe8557] bg-clip-text text-[12px] font-semibold leading-4 text-transparent">AI</span>
                <span className="flex-1">AI执行失败，请重试。</span>
                <button type="button" className="border-0 bg-transparent p-0 text-[12px] font-semibold leading-4 text-[#1677ff] hover:underline" onClick={retryAIAnalysis}>重试</button>
            </div>;
        }
        return <><span className="font-semibold">AÏ</span><span>AI 建议将在文件解析后生成</span></>;
    };

    const renderOverview = () => (
        <div className="px-[32px] pt-2">
            <CreateStepper step={step} />
            <div className={`mt-7 flex h-9 items-center ${aiAnalysisStatus === 'loading' || aiAnalysisStatus === 'error' ? '' : 'gap-2 rounded-lg bg-[var(--color-bg-fill-quaternary,#fafafa)] px-3 text-[12px] text-[#7f65ff]'}`}>{renderAIAnalysisStatus()}</div>
            <div className="mt-5 grid grid-cols-2 gap-x-4 gap-y-5">
                {overviewTextarea('一句话概览', overview, setOverview, true)}
                {overviewTextarea('适合使用', suitable, setSuitable)}
                {overviewTextarea('不适合使用', unsuitable, setUnsuitable)}
                {overviewTextarea('需要提供', requiredInput, setRequiredInput)}
                {overviewTextarea('预期得到', expectedOutput, setExpectedOutput)}
            </div>
        </div>
    );

    const renderPublish = () => (
        <div className="px-[32px] pt-2">
            <CreateStepper step={step} />
            <div className="mt-7 flex items-center gap-2"><h3 className="m-0 text-[20px] font-semibold leading-[26px]">{name || '未命名 Skill'}</h3><span className="rounded-full bg-[#f0f1f2] px-2 py-1 text-[11px] text-[#666a70]">{normalizeSkillVersion(version)}</span><span className="rounded-full bg-[#eff5ce] px-2 py-1 text-[11px] text-[#71821a]">{category}</span><span className="rounded-full bg-[#f0f1f2] px-2 py-1 text-[11px] text-[#484b51]">{levelLabel}</span></div>
            <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">这个 Skill 是做什么的</h4><p className="m-0 mt-4 text-[12px] leading-4 text-[var(--color-text-text-primary,#070808)]">{overview}</p></section>
            <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">可以帮你完成</h4><div className="mt-4 grid grid-cols-4 gap-2">{renderOverviewCards(capabilities, capabilityCardVisuals, aiSuggestionApplied ? 'idle' : aiAnalysisStatus)}</div></section>
            <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">预期效果</h4><div className="mt-4 grid grid-cols-4 gap-2">{renderOverviewCards(outcomes, outcomeCardVisuals, aiSuggestionApplied ? 'idle' : aiAnalysisStatus)}</div></section>
            <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">适用场景</h4><div className="mt-4 grid w-full grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-3"><ScenarioCard suitable lines={splitLines(suitable)} /><ScenarioCard suitable={false} lines={splitLines(unsuitable)} /></div></section>
            <section className="mt-7 pb-2"><h4 className="m-0 text-[14px] font-semibold">使用前需要准备</h4><div className="relative mt-4 grid w-full grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-3">
                <PreparationPreviewCard title="你需要提供" lines={splitLines(requiredInput)} />
                <PreparationPreviewCard title="你会得到" lines={splitLines(expectedOutput)} output />
            </div></section>
        </div>
    );

    return (
        <Dialog open={open} onOpenChange={(nextOpen) => { if (!nextOpen) handleClose(); }}>
            <Dialog.Content type="md" styles={{ content: { width: 588, maxWidth: 'calc(100vw - 24px)', height: `min(${modalHeight}px, calc(100dvh - 24px))`, maxHeight: 'calc(100dvh - 24px)', flex: '0 1 auto', borderRadius: 12 }, body: { minHeight: 0, flex: 1, overflow: 'hidden', padding: 0 } }} withCloseButton closeOnClickOutside={!parsing && !publishing} closeOnEscape={!parsing && !publishing} data-node-id="5341:45218">
                <Dialog.Header className="flex h-[74px] w-full shrink-0 items-center px-[32px]"><h2 className="m-0 text-[20px] font-semibold leading-[26px] text-[var(--color-text-text-primary,var(--app-text))]">新建 Skill</h2></Dialog.Header>
                <Dialog.Body
                    className={`h-full min-h-0 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${step < 2 ? 'overflow-hidden' : 'overflow-y-auto overscroll-contain'}`}
                >
                    {step === 0 ? renderUpload() : null}
                    {step === 1 ? renderBasics() : null}
                    {step === 2 ? renderOverview() : null}
                    {step === 3 ? renderPublish() : null}
                </Dialog.Body>
                <Dialog.Footer className="flex h-[88px] w-full shrink-0 items-center justify-end gap-3 px-[32px]">
                    {step > 0 ? <Button type="secondary" size="md" disabled={parsing || publishing} onClick={() => setStep((current) => Math.max(0, current - 1))}>上一步</Button> : null}
                    {step < 3 ? <Button type="primary" size="md" disabled={(step === 0 && !item) || parsing} onClick={goNext}>下一步</Button> : <Button type="primary" size="md" loading={publishing} onClick={() => void handleCreate()}>发布</Button>}
                </Dialog.Footer>
            </Dialog.Content>
            <input ref={fileInputRef} type="file" accept=".md,.zip,text/markdown,application/zip" className="hidden" onChange={handleFileChange} />
        </Dialog>
    );
}

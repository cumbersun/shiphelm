import { HubPublishLevelHint } from '@/components/HubPublishLevelHint';
import scenarioListCloseIcon from '@/assets/hub/scenario-list-close.svg';
import scenarioListCheckIcon from '@/assets/hub/scenario-list-check.svg';
import { AGENT_SCENES } from './agentScenes';
import { AgentSkillIcon } from './AgentSkillIcon';
import { AgentAnalysisIcon } from './AgentAnalysisIcon';
import suitableScenarioIcon from '@/assets/hub/scenario-suitable.svg';
import unsuitableScenarioIcon from '@/assets/hub/scenario-unsuitable.svg';
import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import { Avatar, Button, Checkbox, Input, Select, Textarea, showNotification } from '@gate/gate-ui';
import { IconRobot as Bot, IconBookmark as Bookmark, IconCheck as Check, IconClipboardCheck as ClipboardCheck, IconFileText as FileText, IconFlag as Flag, IconInfoCircle as Info, IconRotate as RotateCcw, IconSearch as Search, IconSettings as Settings2, IconTarget as Target, IconUser as UserRound, IconSitemap as Workflow } from '@/ui/icons';
import { useUserSkillsQuery } from '@/api/globalSkillApi';
import { analyzeGlobalSkillContent, type SkillOverview, type SkillOverviewCard } from '@/api/spaceSkillApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { Dialog } from '@/ui';

export interface CreateAgentPayload {
    name: string;
    description: string;
    instruction: string;
    skillIds: string[];
    scopeType: 'PRIVATE' | 'PUBLIC';
    scene: string;
    version: string;
    overview: SkillOverview;
}

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onCreated: (payload: CreateAgentPayload) => void;
    publishing: boolean;
    initialValues?: Partial<Pick<CreateAgentPayload, 'name' | 'instruction' | 'skillIds' | 'scene' | 'overview'>>;
    startAtOverview?: boolean;
}

type AnalysisStatus = 'idle' | 'loading' | 'ready' | 'error';

const STEP_LABELS = ['填写信息', '配置能力', '生成概览', '确认发布'] as const;
const MODAL_HEIGHTS = [500, 696, 760, 1334] as const;
const EMPTY_OVERVIEW: SkillOverview = {
    oneLineOverview: '',
    capabilities: [],
    outcomes: [],
    suitableScenarios: [],
    unsuitableScenarios: [],
    requiredInputs: [],
    expectedOutputs: [],
};
const CARD_ICONS = [Target, ClipboardCheck, Workflow, Flag] as const;
const OUTCOME_ICONS = [RotateCcw, Bookmark, Workflow, UserRound] as const;
const CARD_TONES = ['bg-[#dff4fb]', 'bg-[#e1f4e2]', 'bg-[#f1f6ce]', 'bg-[#fae0ec]'] as const;
const FIGMA_TEXTAREA_CONTAINER_STYLE = {
    height: 108,
    width: '100%',
    padding: 0,
    overflow: 'hidden',
    border: 'none',
    outline: 'none',
    boxShadow: 'none',
    borderRadius: 8,
    background: '#f5f6f7',
} satisfies CSSProperties;
const FIGMA_TEXTAREA_INPUT_STYLE = {
    height: 108,
    minHeight: 108,
    width: '100%',
    border: 'none',
    outline: 'none',
    boxShadow: 'none',
    background: 'transparent',
    padding: 12,
    fontSize: 14,
    fontWeight: 500,
    lineHeight: 1.4,
} satisfies CSSProperties;

function splitLines(value: string): string[] {
    return value.split(/\n+/).map((item) => item.trim()).filter(Boolean);
}

function Stepper({ step }: { step: number }) {
    const icons = [Info, Settings2, FileText, Bot] as const;
    return <div className="flex h-8 w-full items-center" aria-label="创建 Agent 步骤">
        {STEP_LABELS.map((label, index) => {
            const Icon = icons[index];
            const complete = index < step;
            const active = index === step;
            return <div className="contents" key={label}>
                <div className="flex h-8 shrink-0 items-center gap-2 rounded-full border border-solid border-[#e7e8e9] bg-white py-1 pl-1 pr-3">
                    <span className={`flex size-6 items-center justify-center rounded-full ${complete || active ? 'bg-[#1e9ff2] text-white' : 'bg-[#eef0f1] text-[#a0a3a7]'}`}>
                        {complete ? <Check size={14} stroke={2.2} /> : <Icon size={13} stroke={1.8} />}
                    </span>
                    <span className="whitespace-nowrap text-[12px] font-medium leading-[15px] text-[#070808]">{label}</span>
                </div>
                {index < STEP_LABELS.length - 1 ? <span aria-hidden="true" className="mx-2 min-w-3" style={{ width: 40, height: 0, flex: '1 1 40px', borderWidth: '1px 0 0', borderStyle: 'dashed', borderColor: index < step ? 'var(--color-brand-primary, #1e9ff2)' : 'var(--color-line-border-subtle, #eceded)' }} /> : null}
            </div>;
        })}
    </div>;
}

function FieldLabel({ children }: { children: React.ReactNode }) {
    return <label className="text-[14px] font-normal leading-[18px] text-[#070808]">{children}</label>;
}

function OverviewCard({ item, index, outcome = false }: { item?: SkillOverviewCard; index: number; outcome?: boolean }) {
    const Icon = (outcome ? OUTCOME_ICONS : CARD_ICONS)[index];
    return <article className="flex min-h-[139px] min-w-0 flex-col items-center rounded-lg border border-solid border-[#f2f3f4] px-2 py-4 text-center">
        <span className={`mb-2 flex size-8 items-center justify-center rounded-md ${CARD_TONES[index]}`}><Icon size={14} stroke={1.7} /></span>
        <strong className="max-w-full break-words text-[12px] font-medium leading-4 text-[#070808]">{item?.title || '等待 AI 生成'}</strong>
        <p className="mt-1 min-h-8 break-words text-[11px] leading-4 text-[#a0a3a7]">{item?.description || 'AI 将根据指令和 Skills 生成'}</p>
    </article>;
}

function ScenarioCard({ suitable, lines }: { suitable: boolean; lines: string[] }) {
    return <article className="flex min-h-[173px] flex-col items-center rounded-lg border border-solid border-[#f2f3f4] px-4 py-4">
        <img src={suitable ? suitableScenarioIcon : unsuitableScenarioIcon} alt="" width={32} height={32} className="block size-[32px] shrink-0" />
        <strong className="mt-2 text-[12px] font-medium leading-4">{suitable ? '适合使用' : '不适合使用'}</strong>
        <ul className="m-0 mt-2 w-fit max-w-full self-center space-y-1 p-0 text-left text-[11px] leading-4 text-[#a0a3a7]" style={{ alignSelf: 'center', textAlign: 'left', listStyle: 'none' }}>
            {(lines.length ? lines : ['等待 AI 生成']).slice(0, 4).map((line) => <li className="flex min-w-0 items-start gap-1 text-left" key={line}><span>{suitable ? <img src={scenarioListCheckIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" /> : <img src={scenarioListCloseIcon} alt="" width={13} height={13} className="block size-[13px] shrink-0" />}</span><span className="min-w-0 break-words">{line}</span></li>)}
        </ul>
    </article>;
}

export function CreateAgentModal({ open, onOpenChange, onCreated, publishing, initialValues, startAtOverview = false }: Props) {
    const [step, setStep] = useState(startAtOverview ? 2 : 0);
    const [name, setName] = useState(initialValues?.name ?? '');
    const [version, setVersion] = useState('0.0.1');
    const [scene, setScene] = useState(initialValues?.scene ?? '开发');
    const [instruction, setInstruction] = useState(initialValues?.instruction ?? '');
    const [skillIds, setSkillIds] = useState<string[]>(initialValues?.skillIds ?? []);
    const [skillSearch, setSkillSearch] = useState('');
    const [overview, setOverview] = useState<SkillOverview>(initialValues?.overview ?? EMPTY_OVERVIEW);
    const [aiSuggestion, setAISuggestion] = useState<SkillOverview | null>(null);
    const [aiSuggestionApplied, setAISuggestionApplied] = useState(false);
    const [analysisError, setAnalysisError] = useState('');
    const [analysisStatus, setAnalysisStatus] = useState<AnalysisStatus>('idle');
    const analysisRequest = useRef(0);
    const currentUser = useCurrentUserStore((state) => state.user);
    const { data: skillData, isLoading: skillsLoading } = useUserSkillsQuery();
    const skills = skillData?.list ?? [];
    const publisher = currentUser?.username || currentUser?.user_key || '当前用户';
    const selectedSkills = useMemo(() => skills.filter((skill) => skillIds.includes(skill.id)), [skillIds, skills]);
    const filteredSkills = useMemo(() => {
        const keyword = skillSearch.trim().toLowerCase();
        return skills.filter((skill) => !keyword || `${skill.displayName || skill.name} ${skill.description || ''}`.toLowerCase().includes(keyword));
    }, [skillSearch, skills]);

    useEffect(() => {
        if (open) return;
        analysisRequest.current += 1;
        setStep(0);
        setName('');
        setVersion('0.0.1');
        setScene('开发');
        setInstruction('');
        setSkillIds([]);
        setSkillSearch('');
        setOverview(EMPTY_OVERVIEW);
        setAnalysisStatus('idle');
        setAISuggestion(null);
        setAISuggestionApplied(false);
    }, [open]);

    const startAnalysis = () => {
        const requestId = ++analysisRequest.current;
        setAnalysisError('');
        setAnalysisStatus('loading');
        setAISuggestion(null);
        setAISuggestionApplied(false);
        const skillContext = selectedSkills.map((skill) => `${skill.displayName || skill.name}：${skill.description || ''}`).join('\n');
        void analyzeGlobalSkillContent({
            name,
            description: instruction,
            content: [`Agent 名称：${name}`, `执行指令：${instruction}`, skillContext ? `已选 Skills：\n${skillContext}` : '未选择 Skills'].join('\n\n'),
        }).then((result) => {
            if (requestId !== analysisRequest.current) return;
            setAISuggestion(result.overview);
            setAnalysisStatus('ready');
        }).catch((error: unknown) => {
            if (requestId !== analysisRequest.current) return;
            setAnalysisError(error instanceof Error ? error.message : 'AI 分析失败，请稍后重试');
            setAnalysisStatus('error');
        });
    };

    useEffect(() => {
        if (open && startAtOverview) startAnalysis();
    }, [open, startAtOverview]);

    const goNext = () => {
        if (step === 0 && !name.trim()) {
            showNotification({ type: 'warning', message: '请输入 Agent 名称' });
            return;
        }
        if (step === 0 && !version.trim()) {
            showNotification({ type: 'warning', message: '请输入版本号' });
            return;
        }
        if (step === 1 && !instruction.trim()) {
            showNotification({ type: 'warning', message: '请输入 Agent 指令' });
            return;
        }
        if (step === 1) startAnalysis();
        setStep((current) => Math.min(3, current + 1));
    };

    const patchOverview = (key: keyof SkillOverview, value: string) => {
        setOverview((current) => ({ ...current, [key]: key === 'oneLineOverview' ? value : splitLines(value) }));
    };

    const renderBasic = () => <div className="px-8 pt-2">
        <Stepper step={step} />
        <div className="mt-7 flex flex-col gap-6">
            <div className="flex flex-col gap-1"><FieldLabel>Agent 名称</FieldLabel><Input value={name} onChange={(event) => setName(event.currentTarget.value)} placeholder="命名规范：业务对象 + 完整任务目标 + Agent，例如：技术方案评审 Agent" classNames={{ wrapper: '!w-full', input: '!h-10 !w-full !rounded-lg !border-0 !bg-[#f5f6f7] !px-3 !text-[14px] !font-medium' }} /></div>
            <div className="grid grid-cols-2 gap-6">
                <div className="flex flex-col gap-1"><FieldLabel>版本号</FieldLabel><Input aria-label="版本号" value={version} onChange={(event) => setVersion(event.currentTarget.value)} classNames={{ wrapper: '!w-full', input: '!h-10 !w-full !rounded-lg !border-0 !bg-[#f5f6f7] !px-3 !text-[14px] !text-[var(--color-text-text-primary,var(--app-text))]' }} /></div>
                <div className="flex flex-col gap-1"><FieldLabel>使用场景</FieldLabel><Select value={scene} onChange={(value: string | null) => setScene(value || '开发')} allowDeselect={false} data={AGENT_SCENES} classNames={{ wrapper: '!w-full', input: '!h-10 !w-full !rounded-lg !border-0 !bg-[#f5f6f7] !px-3 !text-[14px] !font-medium' }} /></div>
            </div>
            <div className="grid grid-cols-2 gap-5">
                <div className="flex flex-col gap-1"><FieldLabel>发布人</FieldLabel><div className="flex h-10 items-center gap-2 rounded-lg bg-[#f5f6f7] px-2 text-[14px] font-medium"><Avatar size={24} src={currentUser?.avatarUrl} name={publisher} /><span className="truncate">{publisher}</span></div></div>
                <div className="flex flex-col gap-1"><FieldLabel>发布级别 <HubPublishLevelHint /></FieldLabel><div className="flex h-10 items-center rounded-md bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-3 text-[14px] font-medium text-[var(--color-text-text-tertiary,#A0A3A7)]">个人级</div></div>
            </div>
        </div>
    </div>;

    const renderCapabilities = () => <div className="px-8 pt-2">
        <Stepper step={step} />
        <div className="mt-7 flex flex-col gap-6">
            <div className="flex flex-col gap-1"><FieldLabel>指令</FieldLabel><Textarea aria-label="Agent 指令" value={instruction} onChange={(event) => setInstruction(event.currentTarget.value)} resize="none" placeholder="识别需求中的目标、范围、业务规则与缺失信息，输出结构化澄清清单。" classNames={{ container: '!h-[108px] !w-full', wrapper: '!h-[108px] !w-full', input: '!rounded-lg' }} styles={{ container: FIGMA_TEXTAREA_CONTAINER_STYLE }} style={FIGMA_TEXTAREA_INPUT_STYLE} /></div>
            <div className="flex flex-col gap-2"><FieldLabel>Skills</FieldLabel>
                <div className="relative"><Search className="pointer-events-none absolute left-3 top-3 z-10 text-[#a0a3a7]" size={16} /><Input value={skillSearch} onChange={(event) => setSkillSearch(event.currentTarget.value)} placeholder="搜索 Skill" classNames={{ wrapper: '!w-full', input: '!h-10 !w-full !rounded-lg !border-0 !bg-[#f5f6f7] !pl-9 !pr-3 !text-[14px]' }} /></div>
                <div className="h-[202px] overflow-y-auto rounded-lg border border-solid border-[#e7e8e9] px-4 py-2 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                    {skillsLoading ? <div className="py-8 text-center text-[12px] text-[#a0a3a7]">正在加载 Skills...</div> : filteredSkills.length ? filteredSkills.map((skill) => {
                        const checked = skillIds.includes(skill.id);
                        return <label key={skill.id} className="flex h-[43px] cursor-pointer items-center gap-3">
                            <Checkbox size={14} checked={checked} onChange={(event) => {
                                const nextChecked = event.currentTarget.checked;
                                setSkillIds((current) => nextChecked ? [...new Set([...current, skill.id])] : current.filter((id) => id !== skill.id));
                            }} />
                            <AgentSkillIcon className="shrink-0 text-[var(--color-icon-icon-tertiary,#9c9c9c)]" />
                            <span className="min-w-0 flex-1"><strong className="block truncate text-[12px] font-medium leading-[17px]">{skill.displayName || skill.name}</strong><span className="block truncate text-[11px] leading-4 text-[#a0a3a7]">{skill.description || '暂无描述'}</span></span>
                        </label>;
                    }) : <div className="py-8 text-center text-[12px] text-[#a0a3a7]">暂无匹配 Skill</div>}
                </div>
            </div>
        </div>
    </div>;

    const listValue = (key: 'suitableScenarios' | 'unsuitableScenarios' | 'requiredInputs' | 'expectedOutputs') => overview[key].join('\n');
    const overviewTextarea = (label: string, key: keyof SkillOverview, value: string, full = false) => <div className={`flex flex-col gap-1 ${full ? 'col-span-2' : ''}`}><FieldLabel>{label}</FieldLabel><Textarea value={value} onChange={(event) => patchOverview(key, event.currentTarget.value)} resize="none" placeholder="等待 AI 建议，也可手动填写" classNames={{ container: '!h-[108px] !w-full', wrapper: '!h-[108px] !w-full', input: '!rounded-lg' }} styles={{ container: FIGMA_TEXTAREA_CONTAINER_STYLE }} style={FIGMA_TEXTAREA_INPUT_STYLE} /></div>;

    const renderOverview = () => <div className="px-8 pt-2">
        <Stepper step={step} />
        <div className={`mt-7 box-border flex h-[36px] w-full items-center gap-3 rounded-[6px] border border-solid px-[10px] py-2 text-[12px] font-normal leading-[16px] ${analysisStatus === 'error' ? 'border-[#ef5b5b] text-[#ef5b5b]' : 'border-[var(--color-line-border-subtle,#f2f3f4)]'}`}>
            <div className="flex min-w-0 flex-1 items-center gap-2">
                <AgentAnalysisIcon />
                <span className="min-w-0 flex-1" style={analysisStatus === 'error' ? undefined : { color: 'var(--color-text-text-primary, #070808)' }}>{analysisStatus === 'loading' ? 'AI 分析中...' : analysisStatus === 'error' ? (analysisError || 'AI 分析失败，请稍后重试') : analysisStatus === 'ready' ? 'AI 已根据 Agent 内容生成概览建议' : 'AI 建议将在分析后生成'}</span>
            </div>
            {analysisStatus === 'error' ? <button type="button" className="shrink-0 border-0 bg-transparent p-0 text-[12px] font-semibold text-[#1677ff]" onClick={startAnalysis}>重试</button> : null}
            {analysisStatus === 'ready' && aiSuggestion ? <button type="button" className="border-0 bg-transparent p-0 text-[12px] font-semibold text-[#6548ff] hover:underline" onClick={() => { setOverview(aiSuggestion); setAISuggestionApplied(true); }}>{aiSuggestionApplied ? '重新填入 AI 建议' : '填入 AI 建议'}</button> : null}
        </div>
        <div className="mt-6 grid grid-cols-2 gap-x-4 gap-y-6">
            {overviewTextarea('一句话概览', 'oneLineOverview', overview.oneLineOverview, true)}
            {overviewTextarea('适合使用', 'suitableScenarios', listValue('suitableScenarios'))}
            {overviewTextarea('不适合使用', 'unsuitableScenarios', listValue('unsuitableScenarios'))}
            {overviewTextarea('需要提供', 'requiredInputs', listValue('requiredInputs'))}
            {overviewTextarea('预期得到', 'expectedOutputs', listValue('expectedOutputs'))}
        </div>
    </div>;

    const capabilityCards = overview.capabilities ?? [];
    const outcomeCards = overview.outcomes ?? [];
    const renderConfirm = () => <div className="px-8 pt-2">
        <Stepper step={step} />
        <div className="mt-7 flex items-center gap-2"><h3 className="m-0 text-[20px] font-semibold leading-[26px]">{name}</h3><span className="rounded-full bg-[#f0f1f2] px-2 py-1 text-[11px] text-[#666a70]">{`v${version.trim().replace(/^v/i, '')}`}</span><span className="rounded-full bg-[#eff5ce] px-2 py-1 text-[11px] text-[#71821a]">{scene}</span><span className="rounded-full bg-[#e8e1f3] px-2 py-1 text-[11px] text-[#553098]">个人级</span></div>
        <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">这个 Agent 是做什么的</h4><p className="m-0 mt-4 text-[12px] leading-4 text-[#666a70]">{overview.oneLineOverview || instruction}</p></section>
        <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">可以帮你完成</h4><div className="mt-4 grid grid-cols-4 gap-2">{Array.from({ length: 4 }, (_, index) => <OverviewCard key={index} item={capabilityCards[index]} index={index} />)}</div></section>
        <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">预期效果</h4><div className="mt-4 grid grid-cols-4 gap-2">{Array.from({ length: 4 }, (_, index) => <OverviewCard key={index} item={outcomeCards[index]} index={index} outcome />)}</div></section>
        <section className="mt-7"><h4 className="m-0 text-[14px] font-semibold">适用场景</h4><div className="mt-4 grid grid-cols-2 gap-3"><ScenarioCard suitable lines={overview.suitableScenarios} /><ScenarioCard suitable={false} lines={overview.unsuitableScenarios} /></div></section>
        <section className="mt-7 pb-2"><h4 className="m-0 text-[14px] font-semibold">使用前需要准备</h4><div className="mt-4 grid grid-cols-2 gap-3">
            {[['你需要提供', overview.requiredInputs], ['你会得到', overview.expectedOutputs]].map(([title, items]) => <article key={title as string} className="min-h-[231px] rounded-xl border border-solid border-[#f2f3f4] p-4"><strong className="block text-[13px] font-medium leading-[17px]">{title}</strong><div className="mt-3 space-y-2 text-[12px] leading-4">{(items as string[]).slice(0, 4).map((item, index) => <div key={item}><b className="font-medium"><img src={scenarioListCheckIcon} alt="" width={13} height={13} className="mr-[3px] inline-block size-[13px] align-middle" />{title === '你需要提供' ? (index < 2 ? '必需' : '建议') : ['工作结果', '依据说明', '风险提示', '待确认项'][index]}</b><p className="ml-4 mt-1 break-words text-[#a0a3a7]">{item}</p></div>)}</div></article>)}
        </div></section>
    </div>;

    return <Dialog open={open} onOpenChange={onOpenChange}>
        <Dialog.Content type="md" withCloseButton closeOnClickOutside={!publishing} closeOnEscape={!publishing} styles={{ content: { width: 588, maxWidth: 'calc(100vw - 24px)', height: `min(${MODAL_HEIGHTS[step]}px, calc(100dvh - 24px))`, maxHeight: 'calc(100dvh - 24px)', flex: '0 1 auto', borderRadius: 12 }, body: { minHeight: 0, flex: 1, overflow: 'hidden', padding: 0 } }}>
            <Dialog.Header className="flex h-[94px] w-full shrink-0 flex-col items-start justify-center px-8"><h2 className="m-0 text-[20px] font-semibold leading-[26px]">新建 Agent</h2><p className="m-0 mt-1 text-[12px] leading-4 text-[#a0a3a7]">配置执行目标、Skills 和运行环境，再生成员工可读的 Agent 概览。</p></Dialog.Header>
            <Dialog.Body className={`h-full min-h-0 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${step === 3 ? 'overflow-y-auto overscroll-contain' : 'overflow-hidden'}`}>
                {step === 0 ? renderBasic() : null}{step === 1 ? renderCapabilities() : null}{step === 2 ? renderOverview() : null}{step === 3 ? renderConfirm() : null}
            </Dialog.Body>
            <Dialog.Footer className="flex h-[88px] w-full shrink-0 items-center justify-end gap-3 px-8">
                {step > 0 ? <Button type="secondary" size="md" disabled={publishing} onClick={() => setStep((current) => Math.max(0, current - 1))}>上一步</Button> : null}
                {step < 3 ? <Button type="primary" size="md" disabled={publishing} onClick={goNext}>下一步</Button> : <Button type="primary" size="md" loading={publishing} onClick={() => onCreated({ name: name.trim(), description: overview.oneLineOverview.trim() || instruction.trim(), instruction: instruction.trim(), skillIds, scopeType: 'PRIVATE', scene, version: version.trim(), overview })}>发布</Button>}
            </Dialog.Footer>
        </Dialog.Content>
    </Dialog>;
}

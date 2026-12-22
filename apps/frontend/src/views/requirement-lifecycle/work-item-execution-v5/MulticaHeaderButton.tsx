import { useExecutionEntry } from '@/lib/analytics/executionUsage';
import { trackUsage } from '@/lib/analytics/usage';
import type { MulticaTarget } from '@/api/multicaApi';
import { EmptyState } from '@/ui/EmptyState';
import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { useRef, useState, type ReactNode } from 'react';
import { Button as GateButton, showNotification, Tooltip } from '@gate/gate-ui';
import { Popover } from '@gate/popover';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import {
    isRequirementTerminated,
    resolveWorkItemExecuteState,
    type WorkItemExecuteState,
} from '../requirementLifecycle';
import { isReviewWorkItem } from '../requirementReviewFlow';
import {
    LocalToolsBotIcon,
    LocalToolsMulticaIcon,
    LocalToolsSpaceIcon,
} from './LocalToolsMenuIcons';
import {
    OptionCard,
    OptionTag,
    PANEL_ROW_HEIGHT,
    panelListMaxHeight,
    PanelBody,
    PanelFooter,
    PanelRadioRow,
    PanelSection,
    PanelShell,
    PanelSubPage,
    ToolChip,
} from './LocalToolsPanelParts';
import {
    hasMulticaToolTarget,
    MulticaToolController,
    type MulticaToolState,
} from './MulticaToolController';

/**
 * 顶栏「Multica」入口，与「本地工具」并列。
 *
 * 从本地工具面板里挪出来的独立面板：执行权限校验与「本地工具」同源
 * （resolveWorkItemExecuteState + 需求终止 + AI 审查任务），唯一的差别是
 * 不依赖 gateway —— 没装本地代理也能用。数据与操作全部来自 MulticaToolController，
 * 这里只负责按 V5 面板原子件把「空间 / Agent」两级选择渲染出来。
 */

interface MulticaHeaderButtonProps {
    requirement?: Requirement;
    workItem?: WorkItem;
    target?: MulticaTarget;
    /** 外部执行权限校验；非空时按钮置灰并在点击时提示，空串=放行 */
    disabledReason?: string;
}

type PanelPage = 'space' | 'agent' | null;

/** Multica 面板只有两张卡片，比本地工具面板窄。 */
const MULTICA_PANEL_WIDTH = 360;

const IconSlot = ({ children }: { children: ReactNode }) => (
    <span aria-hidden className="inline-flex size-[16px] shrink-0 items-center justify-center leading-none">
        {children}
    </span>
);

const listEmpty = (text: string) => (
    <EmptyState className="px-3 py-6 [&>img]:hidden [&>svg]:hidden" label={text} />
);

const listLoading = (
    <div className="flex items-center justify-center gap-2 px-3 py-8 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
        <Loading size={16} />
        加载中
    </div>
);

export function MulticaHeaderButton({ requirement, workItem, target, disabledReason }: MulticaHeaderButtonProps) {
    const [open, setOpen] = useState(false);
    const [page, setPage] = useState<PanelPage>(null);
    const currentUserId = useCurrentUserStore((state) => state.user?.userId);
    // Popover 一次点击会触发两次 onOpenChange；提示由按钮 onClick 发一次，这里只吃掉随后的展开
    const suppressNextOpenRef = useRef(false);

    // 与「本地工具」同一套规则，调用方显式传入 disabledReason（含空串=放行）时信任调用方
    const executeState: WorkItemExecuteState = !workItem
        ? { canExecute: false, reason: '工作项未加载' }
        : requirement && isRequirementTerminated(requirement)
            ? { canExecute: false, reason: '需求已终止，无法执行子任务' }
            : isReviewWorkItem(workItem)
                ? { canExecute: false, reason: 'AI 审查任务不可使用 Multica' }
                : resolveWorkItemExecuteState(workItem, currentUserId);
    const effectiveExecuteState: WorkItemExecuteState =
        disabledReason !== undefined
            ? { canExecute: !disabledReason, reason: disabledReason }
            : executeState;

    const entryUsage = useExecutionEntry('multica', effectiveExecuteState.canExecute ? target?.id ?? workItem?.id : undefined, open);
    if (!target?.id && !hasMulticaToolTarget(workItem)) return null;

    const closePanel = () => {
        setOpen(false);
        setPage(null);
    };
    const backToMain = () => setPage(null);

    const list = (children: ReactNode) => (
        <div
            className="min-h-[80px] w-full overflow-y-auto px-[8px] py-[8px]"
            style={{ maxHeight: panelListMaxHeight(PANEL_ROW_HEIGHT.option) }}
        >
            {children}
        </div>
    );

    const spacePage = (multica: MulticaToolState) => (
        <>
            <PanelSubPage title="选择空间" icon={<LocalToolsSpaceIcon />} onBack={backToMain}>
                {list(
                    multica.workspacesLoading
                        ? listLoading
                        : multica.workspacesError
                            ? <GateButton type="text" onClick={multica.refreshWorkspaces}>加载空间失败，点击重试</GateButton>
                            : multica.workspaces.length === 0
                                ? listEmpty('暂无空间')
                                : multica.workspaces.map((resource) => (
                                <PanelRadioRow
                                    key={resource.id}
                                    title={multica.resourceName(resource)}
                                    checked={multica.workspace?.id === resource.id}
                                    onSelect={() => multica.selectWorkspace(resource)}
                                />
                            )),
                )}
            </PanelSubPage>
            <PanelFooter
                confirmLabel="确认"
                confirmDisabled={!multica.workspace}
                onCancel={backToMain}
                onConfirm={backToMain}
            />
        </>
    );

    const agentPage = (multica: MulticaToolState) => (
        <>
            <PanelSubPage title="选择 Agent" icon={<LocalToolsBotIcon />} onBack={backToMain}>
                {list(
                    !multica.workspace
                        ? listEmpty('请先选空间')
                        : multica.agentsLoading
                            ? listLoading
                            : multica.agentsError
                                ? <GateButton type="text" onClick={multica.refreshAgents}>加载 Agent 失败，点击重试</GateButton>
                                : multica.agents.length === 0
                                    ? listEmpty('暂无 Agent')
                                    : multica.agents.map((resource) => (
                                    <PanelRadioRow
                                        key={resource.id}
                                        title={multica.resourceName(resource)}
                                        checked={multica.agent?.id === resource.id}
                                        onSelect={() => multica.selectAgent(resource)}
                                    />
                                )),
                )}
            </PanelSubPage>
            <PanelFooter
                confirmLabel="确认"
                confirmDisabled={!multica.agent}
                onCancel={backToMain}
                onConfirm={backToMain}
            />
        </>
    );

    const mainPage = (multica: MulticaToolState) => (
        <>
            <PanelBody>
                {/* 授权区常驻：未配置时引导填 Token，已配置时作为「重新配置」入口 */}
                <PanelSection label="授权">
                    <OptionCard
                        icon={<LocalToolsMulticaIcon />}
                        title={multica.credentialReady ? 'API Token 已配置' : '配置 Multica 授权'}
                        subtitle={
                            multica.credentialReady
                                ? '授权有效，点击重新配置'
                                : '填写 API Token 后即可选择空间与 Agent'
                        }
                        tag={
                            multica.credentialReady ? (
                                <OptionTag text="已配置" tone="success" />
                            ) : (
                                <OptionTag text="未配置" tone="muted" />
                            )
                        }
                        onClick={multica.openCredential}
                    />
                </PanelSection>
                {multica.credentialReady ? (
                    <>
                        <PanelSection label="空间">
                            <OptionCard
                                icon={<LocalToolsSpaceIcon />}
                                title={multica.workspace ? '已选空间' : '选择空间'}
                                subtitle={multica.workspace ? '可点击更换' : '选完后加载Agent'}
                                tag={
                                    multica.workspace ? (
                                        <OptionTag text={multica.workspace.name} tone="success" />
                                    ) : (
                                        <OptionTag text="未选" tone="muted" />
                                    )
                                }
                                onClick={() => {
                                    multica.refreshWorkspaces();
                                    setPage('space');
                                }}
                            />
                        </PanelSection>
                        <PanelSection label="Agent">
                            <OptionCard
                                icon={<LocalToolsBotIcon />}
                                title={multica.agent ? '已选Agent' : '选择Agent'}
                                subtitle={multica.workspace ? '基于当前空间' : '请先选空间'}
                                disabled={!multica.workspace}
                                tag={
                                    multica.agent ? (
                                        <OptionTag text={multica.agent.name} tone="success" />
                                    ) : (
                                        <OptionTag text="未选" tone={multica.workspace ? 'muted' : 'disabled'} />
                                    )
                                }
                                onClick={() => {
                                    multica.refreshAgents();
                                    setPage('agent');
                                }}
                            />
                        </PanelSection>
                        <PanelSection label="Issue 初始状态">
                            <div role="radiogroup" aria-label="Issue 初始状态" className="flex w-full items-center gap-[8px]">
                                <ToolChip
                                    label="Backlog"
                                    checked={!multica.startImmediately}
                                    onSelect={() => multica.setStartImmediately(false)}
                                />
                                <ToolChip
                                    label="Todo"
                                    checked={multica.startImmediately}
                                    onSelect={() => multica.setStartImmediately(true)}
                                />
                            </div>
                        </PanelSection>
                    </>
                ) : null}
                {multica.createError && (
                    <p role="alert" className="px-3 text-sm text-[var(--color-text-text-primary)]">
                        {multica.createError}
                    </p>
                )}
            </PanelBody>
            {multica.bound ? (
                <PanelFooter
                    confirmLabel="打开 Multica Issue"
                    confirmDisabled={!multica.boundIssueUrl}
                    onCancel={closePanel}
                    onConfirm={() => {
                        if (!multica.boundIssueUrl) return;
                        closePanel();
                        trackUsage('multica_bound_open', entryUsage);
                        window.open(multica.boundIssueUrl, '_blank', 'noopener,noreferrer');
                    }}
                />
            ) : (
                <PanelFooter
                    confirmLabel="在Multica中打开"
                    confirmDisabled={!multica.credentialReady || !multica.workspace || !multica.agent}
                    busy={multica.creating}
                    onCancel={closePanel}
                    onConfirm={multica.createIssue}
                />
            )}
        </>
    );

    // 与「本地工具」触发按钮同一套几何，用 secondary 区分主次
    const buttonEl = (
        <GateButton
            htmlType="button"
            type="secondary"
            size="sm"
            h={30}
            px={12}
            fz={13}
            radius={99}
            styles={{ section: { marginInlineEnd: 6 } }}
            leftSection={
                <IconSlot>
                    <LocalToolsMulticaIcon />
                </IconSlot>
            }
            className={`shrink-0 ${
                effectiveExecuteState.canExecute ? 'cursor-pointer' : 'cursor-not-allowed opacity-50'
            }`}
            aria-label="Multica"
            aria-expanded={open}
            aria-disabled={!effectiveExecuteState.canExecute}
            onClick={(event) => {
                if (effectiveExecuteState.canExecute) return;
                // 阻止冒泡到 Popover 的 trigger，避免打开面板
                event.preventDefault();
                event.stopPropagation();
                suppressNextOpenRef.current = true;
                showNotification({
                    type: 'warning',
                    message: effectiveExecuteState.reason || '当前任务不可执行',
                });
            }}
        >
            Multica
        </GateButton>
    );

    return (
        <MulticaToolController
            enabled
            workItem={workItem}
            target={target}
            currentUserId={currentUserId}
            menuOpen={open}
            active
            onActivate={() => {}}
            onCloseMenu={closePanel}
        >
            {({ state: multica, dialogs }) => (
                <>
                    <Popover
                        mode="click"
                        position="bottom-end"
                        offset={0}
                        withinPortal
                        zIndex={1400}
                        opened={open}
                        onOpenChange={(next: boolean) => {
                            // Token 弹窗是 portal，里面的焦点/点击会被判成「点到面板外面」，
                            // 弹窗打开期间忽略关闭请求
                            if (!next && multica.credentialDialogOpen) return;
                            // 硬门禁：无权限时不展开，提示已由按钮 onClick 发出
                            if (next && !effectiveExecuteState.canExecute) return;
                            if (next && suppressNextOpenRef.current) {
                                suppressNextOpenRef.current = false;
                                return;
                            }
                            setOpen(next);
                            if (!next) setPage(null);
                        }}
                        content={
                            <PanelShell width={MULTICA_PANEL_WIDTH}>
                                {page === 'space'
                                    ? spacePage(multica)
                                    : page === 'agent'
                                        ? agentPage(multica)
                                        : mainPage(multica)}
                            </PanelShell>
                        }
                    >
                        <div className="inline-flex">
                            {/* 面板打开期间不渲染 Tooltip，否则盖上来后浮层收不回 */}
                            {open ? (
                                buttonEl
                            ) : (
                                <Tooltip
                                    label={
                                        effectiveExecuteState.canExecute
                                            ? 'Multica'
                                            : effectiveExecuteState.reason || '当前任务不可执行'
                                    }
                                    zIndex={1500}
                                >
                                    {buttonEl}
                                </Tooltip>
                            )}
                        </div>
                    </Popover>
                    {dialogs}
                </>
            )}
        </MulticaToolController>
    );
}

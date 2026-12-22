import { create } from 'zustand';
import { persist } from 'zustand/middleware';

export type OnboardingTaskKey = 'requirement' | 'workflow' | 'agent';

export interface OnboardingTask {
    key: OnboardingTaskKey;
    label: string;
    /** 任务列表中显示的一行副标题 */
    description: string;
    steps: OnboardingStep[];
}

export interface OnboardingStep {
    /** data-tour 锚点 ID */
    anchorId: string;
    /**
     * 需要导航到的路由。
     * 特殊值 '__last_board__'：运行时解析为 lastBoardPath（最近访问的需求看板路径）；
     * 若 lastBoardPath 为空则导航到 /project-space/requirements。
     */
    routePath?: string;
    stepLabel: string;
    content: string;
    /**
     * 点击「下一步」时，自动 click 当前锚点元素，再推进步骤。
     * 用于需要用户先触发某个按钮（如打开抽屉）才能看到下一步锚点的场景。
     */
    clickAnchorOnNext?: boolean;
    /** clickAnchorOnNext 触发后等待多少毫秒再推进步骤（默认 350ms） */
    clickAnchorDelay?: number;
    /**
     * 点击「上一步」时，自动 click 指定 data-tour 元素，再退回步骤。
     * 用于需要先关闭某个弹层（如抽屉）才能回到上一步锚点的场景。
     */
    clickAnchorOnPrev?: string;
    /** clickAnchorOnPrev 触发后等待多少毫秒再退回步骤（默认 350ms） */
    clickAnchorOnPrevDelay?: number;
    /**
     * 等待锚点出现后再正式展示气泡（锚点不在 DOM 时先展示等待提示）。
     * 适用于需要先导航到某页面、等页面渲染完才能找到锚点的步骤。
     */
    waitForAnchor?: boolean;
    /** waitForAnchor 时显示的等待提示文案（默认：正在进入页面，请稍候…） */
    waitHint?: string;
}

/** 特殊路由 token：解析为最近访问的需求看板路径 */
export const ROUTE_LAST_BOARD = '__last_board__';

export const ONBOARDING_TASKS: OnboardingTask[] = [
    {
        key: 'requirement',
        label: '创建第一个需求',
        description: '从工作台新增需求',
        steps: [
            {
                anchorId: 'tour-add-requirement-btn',
                routePath: '/project-space/requirements',
                stepLabel: 'step 1/3',
                content: '点击【新增需求】按钮，创建需求',
                clickAnchorOnNext: true,
                clickAnchorDelay: 450,
            },
            {
                anchorId: 'tour-requirement-title-field',
                stepLabel: 'step 2/3',
                content: '填写带 * 必填项',
                waitForAnchor: true,
                waitHint: '等待表单加载…',
                clickAnchorOnPrev: 'tour-create-form-cancel',
                clickAnchorOnPrevDelay: 300,
            },
            {
                anchorId: 'tour-create-requirement-btn',
                stepLabel: 'step 3/3',
                content: '所有必填项填写完毕后，点击【创建需求】按钮完成创建',
            },
        ],
    },
    {
        key: 'workflow',
        label: '看懂工作流',
        description: '挑选节点 / 负责人 / 排期',
        steps: [
            // step 0：仅在没有 lastBoardPath 时作为起点；有 lastBoardPath 或已在详情页时跳过
            {
                anchorId: 'tour-first-requirement-row',
                routePath: '/project-space/requirements',
                stepLabel: 'step 1/4',
                content: '点击【下一步】将自动进入第一个需求详情',
                waitForAnchor: true,
                waitHint: '正在进入需求列表…',
                clickAnchorOnNext: true,
                clickAnchorDelay: 1200,
            },
            {
                anchorId: 'tour-phase-node-select',
                routePath: ROUTE_LAST_BOARD,
                stepLabel: 'step 2/4',
                content: '勾选需求所需要的节点',
                waitForAnchor: true,
                waitHint: '正在进入需求详情，请稍候…',
            },
            {
                anchorId: 'tour-node-schedule',
                stepLabel: 'step 3/4',
                content: '填写该节点的负责人，排期以及估分',
            },
            {
                anchorId: 'tour-view-node-detail',
                stepLabel: 'step 4/4',
                content: '点击**【去执行节点】**，进入 Agent 协作执行页面',
            },
        ],
    },
    {
        key: 'agent',
        label: 'Agent 协作流程',
        description: '选 Skill → 执行 → 回传',
        /**
         * step 0：需求列表，仅在没有 lastBoardPath 时作为起点。
         * 前置步骤（index 1-2）用于从需求看板导航到执行页；
         * 后 5 步（index 3-7）在执行页内完成引导。
         * OnboardingCard 根据当前页面状态决定 initialStep：
         *   - 已在执行页 → 3
         *   - 有 lastBoardPath → 1
         *   - 无 lastBoardPath → 0
         */
        steps: [
            // ── 前置：需求列表 ──
            {
                anchorId: 'tour-first-requirement-row',
                routePath: '/project-space/requirements',
                stepLabel: 'step 1/8',
                content: '点击【下一步】将自动进入第一个需求详情',
                waitForAnchor: true,
                waitHint: '正在进入需求列表…',
                clickAnchorOnNext: true,
                clickAnchorDelay: 1200,
            },
            // ── 前置：看板 → 执行页 ──
            {
                anchorId: 'tour-phase-flow-progress',
                routePath: ROUTE_LAST_BOARD,
                stepLabel: 'step 2/8',
                content: '在流程图中找到**您负责的节点**，点击节点卡片选中它',
                waitForAnchor: true,
                waitHint: '正在进入需求详情，请稍候…',
            },
            {
                anchorId: 'tour-view-node-detail',
                stepLabel: 'step 3/8',
                content: '点击**【去执行节点】**，进入 Agent 协作执行页面',
                clickAnchorOnNext: true,
                clickAnchorDelay: 600,
            },
            // ── 执行页内引导 ──
            {
                anchorId: 'tour-upstream-docs',
                stepLabel: 'step 4/8',
                content: '左侧汇聚了需求各节点的**上游文档**\n执行任务时，这些语料会作为上下文一并提供给 AI',
                waitForAnchor: true,
                waitHint: '正在等待执行页面加载…',
            },
            {
                anchorId: 'tour-agent-selector-tabs',
                stepLabel: 'step 5/8',
                content: '在这里选择**数字员工**或 **Skill** 来执行任务\n数字员工是配置好的 AI 角色，Skill 是具体的执行脚本',
            },
            {
                anchorId: 'tour-user-prompt',
                stepLabel: 'step 6/8',
                content: '**补充要求**框可以为本次任务追加具体描述\n系统会将其与节点上下文一并发送给执行工具',
            },
            {
                anchorId: 'tour-execute-task-btn',
                stepLabel: 'step 7/8',
                content: '点击**【执行任务】**选择具体的执行方式\n当前支持唤起本地编码工具执行，平台内执行即将上线',
            },
            {
                anchorId: 'tour-output-panel',
                stepLabel: 'step 8/8',
                content: '右侧面板实时展示**任务执行进度与结果**\nAgent 完成后，产出物也会在此处归档预览\n\nAI 完成任务后，请明确告知 AI **「确认完成」** 或 **「上报平台」**，AI 会自主将任务进度同步到平台',
            },
        ],
    },
];

interface OnboardingState {
    /** 任务列表浮层是否展开 */
    isExpanded: boolean;
    /** 当前 Spotlight 激活的任务 */
    activeTaskKey: OnboardingTaskKey | null;
    /** 当前 Spotlight 步骤（0-based） */
    activeStep: number;
    /** 本次任务的起始步（startTask 时传入的 initialStep），用于限制「上一步」的边界 */
    activeStartStep: number;
    /**
     * 最近访问的需求看板路径（含 query string），持久化。
     * 供 workflow / agent 引导跳转时使用。
     */
    lastBoardPath: string | null;
    /** 用户是否已永久关闭新手引导，关闭后不再自动弹出 */
    isDismissed: boolean;

    // actions
    setExpanded: (v: boolean) => void;
    startTask: (key: OnboardingTaskKey, initialStep?: number) => void;
    nextStep: () => void;
    prevStep: () => void;
    finishTask: () => void;
    exitSpotlight: () => void;
    setLastBoardPath: (path: string) => void;
    dismiss: () => void;
}

export const useOnboardingStore = create<OnboardingState>()(
    persist(
        (set, get) => ({
            isExpanded: false,
            activeTaskKey: null,
            activeStep: 0,
            activeStartStep: 0,
            lastBoardPath: null,
            isDismissed: false,

            setExpanded: (v) => set({ isExpanded: v }),
            dismiss: () => set({ isDismissed: true, isExpanded: false }),

            startTask: (key, initialStep = 0) => {
                set({ activeTaskKey: key, activeStep: initialStep, activeStartStep: initialStep, isExpanded: false });
            },

            nextStep: () => {
                const { activeTaskKey, activeStep } = get();
                if (!activeTaskKey) return;
                const task = ONBOARDING_TASKS.find((t) => t.key === activeTaskKey);
                if (!task) return;
                if (activeStep < task.steps.length - 1) {
                    set({ activeStep: activeStep + 1 });
                }
            },

            prevStep: () => {
                const { activeStep, activeStartStep } = get();
                if (activeStep > activeStartStep) {
                    set({ activeStep: activeStep - 1 });
                }
            },

            finishTask: () => {
                set({ activeTaskKey: null, activeStep: 0, isExpanded: false });
            },

            exitSpotlight: () => {
                set({ activeTaskKey: null, activeStep: 0 });
            },

            setLastBoardPath: (path) => set({ lastBoardPath: path }),
        }),
        {
            name: 'aicp-onboarding-v1',
            partialize: (state) => ({
                lastBoardPath: state.lastBoardPath,
                isDismissed: state.isDismissed,
            }),
        },
    ),
);

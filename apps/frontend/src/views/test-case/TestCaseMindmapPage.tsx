import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useDebounce } from 'ahooks';
import { ArrowLeft, ClipboardPaste, Crosshair, Download, FileDown, FileText, FolderPlus, ListChecks, Plus, RotateCcw, Trash2 } from 'lucide-react';
import {
    type MindElixirInstance,
    type NodeObj,
    type Operation,
    type Options,
    type Topic,
} from 'mind-elixir';
import { Form } from 'antd';
import { Button, Modal, Select, Textarea, Tooltip, showNotification } from '@gate/gate-ui';
import { DangerConfirmDialog, RightDrawer, SearchInput, SectionLoading, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { ArtifactPreviewBody } from '@/components/ArtifactPreviewBody';
import { IconFileText, IconSitemap } from '@/ui/icons';
import { FeedbackFormItem } from '@/ui/FormFieldFeedback';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { useDocumentTitle } from '@/views/navigation';
import { useNavigationCapabilitiesQuery } from '@/api/globalNavigationApi';
import {
    applyCaseMarkdownOps,
    caseMarkdownDownloadUrl,
    caseMarkdownXMindUrl,
    caseQueryKeys,
    deleteCaseGroup,
    deleteCaseMarkdownDraft,
    fetchCaseGroupDeleteCheck,
    fetchCaseMarkdownContent,
    fetchCaseMarkdownDraft,
    fetchCaseSetChanges,
    fetchCaseSetGraph,
    moveCase,
    putCaseMarkdownDraft,
    renameCaseGroup,
    replaceCaseMarkdownContent,
    rollbackCaseMarkdown,
    useCaseFieldDefsQuery,
    useCaseMarkdownContentQuery,
    useCaseReviewQuery,
    useCaseSetGraphQuery,
    useCaseSetReviewsQuery,
    useCaseSetVersionsQuery,
    useCaseTagsQuery,
    usePublishCaseSetMutation,
    type CaseCommitConflictItem,
    type CaseData,
    type CaseGraphCase,
    type CaseGroupDeleteMode,
} from '@/api/testCase';
import {
    buildCaseMindNode,
    buildCaseMindmap,
    CASE_MIND_ROOT_ID,
    caseNodeId,
    EMPTY_FIELD_TEXT,
    findCaseByNodeId,
    findNodeAncestorIds,
    isNoteNodeId,
    searchCaseMindNodes,
    type CaseMindmapModel,
    type CaseMindmapSource,
} from './caseGraph';
import { CaseImportWizard } from './CaseImportWizard';
import { CaseMindmapCanvas, type CanvasHooks } from './CaseMindmapCanvas';
import { CaseDetailDrawer } from './CaseDetailDrawer';
import { CaseMarkdownEditPanel, type MdEditSelection } from './CaseMarkdownEditPanel';
import { CaseMindContextMenu, type CaseMindContextItem, type CaseMindContextMenuState } from './CaseMindContextMenu';
import { mindZoomStepScale } from './mindZoom';
import { CaseMindViewBar } from './CaseMindViewBar';
import { CaseMindFilterBar } from './CaseMindFilterBar';
import { applyLevel, currentLevel, levelTargets, type LevelTarget } from './mindLevels';
import { collectCaseFilterOptions, emptyCaseFilters, filterCaseIds, type CaseFilterState } from './caseFilters';
import {
    applyFieldEdit,
    applyStepOp,
    CASE_PRIO,
    CASE_STATUS,
    CASE_STATUS_FIELD,
    CASE_STATUS_MENU,
    caseStatusName,
    fieldValue,
    newCaseBody,
    normalizePriority,
    ONLY_ONE_STEP,
    parseFields,
    removeField,
    writeStatusLine,
    type FieldMark,
} from './markdownFields';
import { applyMdOpsToGraph, classifyMdNode, computeMdAfterGroupId, computeMdAfterId, decideMdNewNodeKind, predictMdNewNodeKind, tempKindsFromList, tempKindsToList } from './markdownEdit';
import { useMarkdownEdit } from './useMarkdownEdit';
import { getApiErrorCode } from '@/utils/request';
import {
    applyDraftToGraph,
    classifyDraftNode,
    computeCaseMoveAfterId,
    countDraftChanges,
    decideNewNodeKind,
    predictNewNodeKind,
    groupKeyOfParent,
    parseCaseTitleFromTopic,
    TEMP_CASE_NODE_PREFIX,
    TEMP_GROUP_NODE_PREFIX,
} from './caseDraft';
import { useCaseDraft } from './useCaseDraft';
import { CaseEditPanel, type CaseEditSelection } from './CaseEditPanel';
import { CaseReviewPanel } from './CaseReviewPanel';
import { CaseMarkdownReviewPanel, type CaseMarkdownReviewTarget } from './CaseMarkdownReviewPanel';
import { CaseGroupDeleteDialog, type CaseGroupDeleteTarget } from './CaseGroupDeleteDialog';
import { CaseCommitConflictDialog, CaseDraftMergeDialog } from './CaseConflictDialogs';
import {
    getBlockingOpLabel,
    getCaseErrorMessage,
    getCommitSourceLabel,
    getReviewStatusLabel,
    getReviewStatusTag,
    isPublishNoChangesError,
} from './enums';
import { formatCaseDateTime } from './format';

const WORKING_COPY_VERSION = 0;

let tempNodeSeq = 0;
function makeTempNodeId(prefix: string): string {
    tempNodeSeq += 1;
    return `${prefix}${Date.now().toString(36)}${tempNodeSeq.toString(36)}${Math.random().toString(36).slice(2, 6)}`;
}

/** 右侧抽屉页签。「提案」页（CaseProposalPanel）2026-11-18 起隐藏入口、代码保留：MCP 对 md 集合的写入也会生成提案但这里看不到，等提案链路理顺再放回。 */
type DrawerTab = 'edit' | 'review';

/** 缩放并锚定视窗中心（照 qc-infra mindZoomAt）：取离视窗中心最近的节点作参照，按精确比例反推滚动补偿。 */
function mindZoomAt(me: MindElixirInstance, newScale: number): void {
    const scale = Math.max(0.1, Math.min(5, newScale));
    const mc = me.container;
    const cr = mc.getBoundingClientRect();
    const cx = cr.left + mc.clientWidth / 2;
    const cy = cr.top + mc.clientHeight / 2;
    let ref: Element | null = null;
    let best = Infinity;
    mc.querySelectorAll('me-tpc').forEach((el) => {
        const b = el.getBoundingClientRect();
        if (b.width < 1) return;
        const d = Math.hypot(b.left + b.width / 2 - cx, b.top + b.height / 2 - cy);
        if (d < best) {
            best = d;
            ref = el;
        }
    });
    const s0 = me.scaleVal || 1;
    if (!ref) {
        me.scale(scale);
        return;
    }
    const b0 = (ref as Element).getBoundingClientRect();
    const b0x = b0.left + b0.width / 2;
    const b0y = b0.top + b0.height / 2;
    me.scale(scale);
    void mc.scrollWidth; // 强制 reflow，下面测到的是缩放终值
    const ratio = scale / s0;
    const targetX = cx - (cx - b0x) * ratio;
    const targetY = cy - (cy - b0y) * ratio;
    const b1 = (ref as Element).getBoundingClientRect();
    mc.scrollLeft += b1.left + b1.width / 2 - targetX;
    mc.scrollTop += b1.top + b1.height / 2 - targetY;
}

/** 回到顶部（照 qc-infra 回到脑图顶部）：比例调到可读档（宽度自适应、75%~100%），再把内容左上角滚到视窗左上。 */
function mindBackTop(me: MindElixirInstance, onScaled?: () => void): void {
    requestAnimationFrame(() => {
        requestAnimationFrame(() => {
            const nw = me.nodes.offsetWidth || 1;
            const cw = me.container.clientWidth || 1;
            me.scale(Math.max(0.75, Math.min(1, (cw - 40) / nw)));
            onScaled?.();
            requestAnimationFrame(() => {
                const mc = me.container;
                const cr = mc.getBoundingClientRect();
                const nr = me.nodes.getBoundingClientRect();
                mc.scrollTop += nr.top - (cr.top + 12);
                mc.scrollLeft += nr.left - (cr.left + 12);
            });
        });
    });
}

function isTextEntryElement(target: EventTarget | null): boolean {
    const el = target as HTMLElement | null;
    if (!el || typeof el.closest !== 'function') return false;
    const tag = el.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable || Boolean(el.closest('[contenteditable="true"]'));
}

interface MdActions {
    addStep: (caseId: string, afterIndex: number | null) => void;
    deleteStep: (caseId: string, index: number) => void;
    moveStep: (caseId: string, index: number, dir: -1 | 1) => void;
    clearField: (caseId: string, mark: FieldMark) => void;
    applyField: (caseId: string, mark: FieldMark, value: string) => void;
}

/**
 * 脑图工作区：工作副本可编辑（mind-elixir 编辑 + 个人草稿三级保存 + 冲突 UI +
 * 评审/提案面板）；历史版本或 blocking_op 非空保持只读。
 */
export function TestCaseMindmapPage() {
    const { t } = useTranslation();
    const queryClient = useQueryClient();
    const { id: setId } = useParams<{ id: string }>();
    const [searchParams] = useSearchParams();
    const [version, setVersion] = useState(WORKING_COPY_VERSION);
    const [selectedCase, setSelectedCase] = useState<CaseGraphCase | null>(null);
    const [selectedNodeId, setSelectedNodeId] = useState('');
    const [drawerOpen, setDrawerOpen] = useState(false);
    const [drawerTab, setDrawerTab] = useState<DrawerTab>('edit');
    const [publishOpen, setPublishOpen] = useState(false);
    const [rebuildTick, setRebuildTick] = useState(0);
    const [extraCommits, setExtraCommits] = useState(0);
    const [commitConflicts, setCommitConflicts] = useState<CaseCommitConflictItem[] | null>(null);
    const [commitPending, setCommitPending] = useState(false);
    const [mergeResolving, setMergeResolving] = useState(false);
    const [discardOpen, setDiscardOpen] = useState(false);
    const [discarding, setDiscarding] = useState(false);
    const [nodeSearch, setNodeSearch] = useState('');
    const [searchCursor, setSearchCursor] = useState(0);
    const [emptyImportOpen, setEmptyImportOpen] = useState(false);

    const graphQuery = useCaseSetGraphQuery(setId, version, { refetchOnWindowFocus: false });
    const versionsQuery = useCaseSetVersionsQuery(setId);
    const publishMutation = usePublishCaseSetMutation();

    const graph = graphQuery.data;
    useDocumentTitle(graph?.set?.name);
    /** md 真源集合（§21）：由 Markdown 文档读时解析，只读；版本即推送次数，version=0 读最新。 */
    const isMarkdown = Boolean(graph?.set.doc_key);
    const mdEditable = graph?.set.markdown_format === 'case_design' || graph?.set.markdown_format === 'aacw';
    /** 纯文档（认不出用例格式时按原文保存）：不画脑图，直接渲染 md 原文。 */
    const isPlain = graph?.set.markdown_format === 'plain';
    /** md 集合可切到「查看 md 原文」：文档写法和解析规则对不上时，脑图字段会不全，原文能看到全部内容。 */
    const [mdDocView, setMdDocView] = useState(false);
    const showDocument = isPlain || (isMarkdown && mdDocView);
    const docContentQuery = useCaseMarkdownContentQuery(setId, version, showDocument);
    const showDocumentRef = useRef(showDocument);
    showDocumentRef.current = showDocument;
    useEffect(() => {
        setMdDocView(false);
    }, [setId]);
    /** 普通集合草稿用例的节点徽标文案；md 集合用例数按解析条数算，不标草稿。 */
    const draftLabel = isMarkdown ? undefined : t('caseManagement.enums.lifecycle.DRAFT');
    const draftLabelRef = useRef(draftLabel);
    draftLabelRef.current = draftLabel;

    // 返回列表不丢 spaceId（TC_M01_034）：URL 参数优先，缺省回退集合数据
    const spaceId = searchParams.get('spaceId') || graph?.set.space_id || '';
    const backToListPath = spaceId ? `/test-cases?spaceId=${encodeURIComponent(spaceId)}` : '/test-cases';

    const isWorkingCopy = version === WORKING_COPY_VERSION;
    const editMode = isWorkingCopy && Boolean(graph) && !graph?.set.blocking_op && !isMarkdown;
    /** md 集合编辑态（§21.5）：最新版本、未被占用、方言可编辑；操作先记入本地队列，「保存」整批落新版本。 */
    const mdEditMode = isMarkdown && mdEditable && isWorkingCopy && Boolean(graph) && !graph?.set.blocking_op;
    // 进行中评审的本轮标记（通过 / 待修复 / 疑问）：画成节点角标色、推导页头的集合评审状态；与评审面板共用同一份查询缓存，
    // 打标后只就地改节点，不重建画布（重建会把分组折回去、视口跳回根节点、丢掉选中）。
    const reviewsQuery = useCaseSetReviewsQuery(setId, editMode);
    const openReviewId = useMemo(() => (reviewsQuery.data ?? []).find((head) => head.status === 'OPEN')?.id, [reviewsQuery.data]);
    const openReviewQuery = useCaseReviewQuery(openReviewId, editMode);
    const reviewMarks = useMemo(() => {
        const marks = new Map<string, string>();
        for (const item of openReviewQuery.data?.scope_items ?? []) {
            if (item.mark_state !== 'NONE') marks.set(item.case_id, item.mark_state);
        }
        return marks;
    }, [openReviewQuery.data]);
    const reviewMarksRef = useRef(reviewMarks);
    reviewMarksRef.current = reviewMarks;
    /** 页头评审状态：有进行中评审时按本轮标记推导（任一待修复 → 待修复，否则评审中），与服务端聚合规则一致；没有就用图谱里的物化值 */
    const headerReviewStatus = graph
        ? (openReviewId ? (Array.from(reviewMarks.values()).includes('NEED_FIX') ? 'NEED_FIX' : 'IN_REVIEW') : graph.set.effective_review_status)
        : undefined;
    const mdEditModeRef = useRef(mdEditMode);
    mdEditModeRef.current = mdEditMode;
    const mdEdit = useMarkdownEdit();
    const mdEditRef = useRef(mdEdit);
    mdEditRef.current = mdEdit;
    const [mdSaving, setMdSaving] = useState(false);
    const [mdDiscardOpen, setMdDiscardOpen] = useState(false);
    // 既有分组删除确认（立即生效，2026-11-25）
    const [groupDelete, setGroupDelete] = useState<CaseGroupDeleteTarget | null>(null);
    const [groupDeleting, setGroupDeleting] = useState(false);
    const [rollbackOpen, setRollbackOpen] = useState(false);
    const [rollbackPending, setRollbackPending] = useState(false);
    const [rawEditOpen, setRawEditOpen] = useState(false);
    // 全文编辑的正文交给表单：空正文 / 解析不出用例时错误显示在文本框下方并标红（与需求新建同口径）
    const [rawEditForm] = Form.useForm<{ content: string }>();
    const [rawEditBase, setRawEditBase] = useState(0);
    const [rawEditLoading, setRawEditLoading] = useState(false);
    const [rawEditSaving, setRawEditSaving] = useState(false);
    const draftRestoredForRef = useRef('');
    const draftTimerRef = useRef<number | null>(null);
    const draftPrevCountRef = useRef(0);
    // ===== 视图条 / 筛选条 / 右键菜单 / 展开记忆（照 qc-infra 脑图页） =====
    const [filters, setFiltersState] = useState<CaseFilterState>(() => emptyCaseFilters());
    const [zoomPercent, setZoomPercent] = useState(100);
    const [fullscreen, setFullscreen] = useState(false);
    const [ctxMenu, setCtxMenu] = useState<CaseMindContextMenuState | null>(null);
    const [levelTick, setLevelTick] = useState(0);
    const [mdSaveConfirmOpen, setMdSaveConfirmOpen] = useState(false);
    const expandMemoryRef = useRef(new Map<string, boolean>());
    const selectedNodeIdRef = useRef('');
    selectedNodeIdRef.current = selectedNodeId;
    /** 标用例状态后画布要重建（新实例缩放复位、视口回到根节点）：标之前记下选中节点的屏幕位置与缩放，重建好后摆回原位 */
    const viewAnchorRef = useRef<{ nodeId: string; left: number; top: number; scale: number } | null>(null);
    const modelRef = useRef<CaseMindmapModel | null>(null);
    const mdSourceRef = useRef<CaseMindmapSource | null>(null);
    const mdActionsRef = useRef<MdActions>({ addStep: () => undefined, deleteStep: () => undefined, moveStep: () => undefined, clearField: () => undefined, applyField: () => undefined });

    const casesById = useMemo(() => {
        const map = new Map<string, CaseGraphCase>();
        for (const caseItem of graph?.cases ?? []) map.set(caseItem.id, caseItem);
        return map;
    }, [graph]);
    const casesByIdRef = useRef(casesById);
    casesByIdRef.current = casesById;
    const graphRef = useRef(graph);
    graphRef.current = graph;

    const instanceRef = useRef<MindElixirInstance | null>(null);
    /** 行内编辑收尾回调（定义在 findTopicEl 之后，operation 监听里经 ref 调用） */
    const restoreCaseNodeViewRef = useRef<(nodeId: string) => void>(() => undefined);
    const forcedExpandRef = useRef(false);
    /** 跨重建的展开记忆：从画布实况抄回各节点 expanded；筛选态下分组是被强制展开的，不进记忆。 */
    const captureExpandState = useCallback(() => {
        const me = instanceRef.current;
        if (!me?.nodeData) return;
        const memory = expandMemoryRef.current;
        const forced = forcedExpandRef.current;
        const walk = (node: NodeObj) => {
            if (!(forced && node.id.startsWith('g__'))) memory.set(node.id, node.expanded !== false);
            for (const child of node.children ?? []) walk(child);
        };
        walk(me.nodeData);
    }, []);
    const setFilters = useCallback((next: CaseFilterState) => {
        captureExpandState();
        setFiltersState(next);
    }, [captureExpandState]);

    const draft = useCaseDraft({
        setId,
        enabled: editMode,
        onCommitted: (result) => {
            setExtraCommits(0);
            setCommitConflicts(null);
            showNotification({
                type: 'success',
                message: t('caseManagement.draft.saveSuccess', {
                    created: result.created?.length ?? 0,
                    updated: result.updated?.length ?? 0,
                    deleted: result.deleted?.length ?? 0,
                }),
            });
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph', setId] });
            void queryClient.invalidateQueries({ queryKey: caseQueryKeys.versions(setId ?? '') });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        },
        onDraftReplaced: () => setRebuildTick((tick) => tick + 1),
    });
    const draftRef = useRef(draft);
    draftRef.current = draft;

    // 画布刷新后 move 产生的本地 commit 计数归零（graph 数据已带最新 commit_seq）
    useEffect(() => {
        setExtraCommits(0);
    }, [graph]);

    /** md 集合的当前图谱（图谱 + 待保存 ops）：筛选计数、右键菜单的分组列表、画布都从它取；
     *  只在画布要重建的时机重算（显式重建 / 撤销重做 / 筛选变化），重算时读最新 ops——画布上的改动平时由 mind-elixir 就地生效，
     *  但凡重建就必须叠加当前队列，否则改名、删除会回到旧值而队列里仍记着。 */
    const mdSource = useMemo<CaseMindmapSource | null>(() => {
        if (!graph || isPlain) return null;
        void rebuildTick;
        void mdEdit.historyTick;
        void filters;
        const ctl = mdEditRef.current;
        return mdEditMode && ctl.count > 0 ? applyMdOpsToGraph(graph, ctl.getOps()) : graph;
    }, [filters, graph, isPlain, mdEditMode, rebuildTick, mdEdit.historyTick]);
    mdSourceRef.current = mdSource;
    const filterOptions = useMemo(() => collectCaseFilterOptions(mdSource?.cases ?? []), [mdSource]);
    const visibleCaseIds = useMemo(
        () => (mdSource ? filterCaseIds(mdSource.cases ?? [], mdSource.groups ?? [], filters) : null),
        [filters, mdSource],
    );
    forcedExpandRef.current = Boolean(visibleCaseIds);

    const model = useMemo(() => {
        if (!graph || isPlain) return null;
        // rebuildTick 控制重建时机，草稿内容在重建时读取最新快照；
        // 撤销/重做也按 historyTick 重建：撤到 0 步时 mdSource 回到原 graph 对象（引用没变），单靠 mdSource 不会触发
        void rebuildTick;
        void mdEdit.historyTick;
        const options = { descriptionLabel: t('caseManagement.mindmap.groupDescription'), draftLabel };
        if (!editMode) {
            // md 集合：字段子节点 + 筛选放行集 + 展开记忆（恢复草稿 / 放弃修改 / 撤销重做时按「图谱 + 待保存 ops」重建画布）
            return buildCaseMindmap(mdSource ?? graph, true, {
                ...options,
                detailNodes: isMarkdown,
                dialect: graph.set.markdown_format,
                visibleCaseIds,
                expandedById: expandMemoryRef.current,
                forceExpandGroups: Boolean(visibleCaseIds),
            });
        }
        // 评审标记走 ref：标记变化不重建画布，由下面的 effect 就地改角标；重建时（图谱刷新等）按最新标记画
        return buildCaseMindmap(applyDraftToGraph(graph, draftRef.current.getState()), true, { ...options, reviewMarks: reviewMarksRef.current });
    }, [draftLabel, graph, editMode, isMarkdown, isPlain, mdEdit.historyTick, mdSource, rebuildTick, t, visibleCaseIds]);
    modelRef.current = model;

    const fieldDefsQuery = useCaseFieldDefsQuery(graph?.set.business_id, editMode);
    const tagsQuery = useCaseTagsQuery(graph?.set.business_id, editMode);
    // 导入向导新建集合的业务线级联按能力位裁剪（与列表页共用同一份缓存）。
    const capabilitiesQuery = useNavigationCapabilitiesQuery();
    const availableBusinessIds = useMemo(
        () => capabilitiesQuery.data?.testCaseAccess?.available_business_ids ?? [],
        [capabilitiesQuery.data?.testCaseAccess],
    );

    // ===== 画布操作 → 草稿 =====

    const requestRebuild = useCallback(() => {
        captureExpandState();
        setRebuildTick((tick) => tick + 1);
    }, [captureExpandState]);

    const refreshGraph = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: ['case-set-graph', setId] });
    }, [queryClient, setId]);

    const warnBlocked = useCallback((key: string): false => {
        showNotification({ type: 'warning', message: t(key) });
        return false;
    }, [t]);

    const performExistingCaseMove = useCallback(async (caseId: string, groupId: string, afterId?: string) => {
        const caseItem = casesByIdRef.current.get(caseId);
        if (!caseItem) return;
        try {
            await moveCase(caseId, { group_id: groupId, after_id: afterId, base_version: caseItem.case_version });
            setExtraCommits((count) => count + 1);
            showNotification({ type: 'success', message: t('caseManagement.mindmapEdit.moveSuccess') });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
            refreshGraph(); // 回滚画布到服务端结构
        }
    }, [refreshGraph, t]);

    /** 既有分组改名（2026-11-25）：行内编辑收尾即调接口、立即生效；空名或失败按服务端数据重建画布。 */
    const performExistingGroupRename = useCallback(async (groupId: string, topic: string) => {
        const name = topic.trim();
        if (name === graphRef.current?.groups?.find((group) => group.id === groupId)?.name) return;
        if (!name) {
            warnBlocked('caseManagement.mindmapEdit.groupNameEmpty');
            requestRebuild();
            return;
        }
        try {
            await renameCaseGroup(groupId, name);
            showNotification({ type: 'success', message: t('caseManagement.mindmapEdit.groupRenamed') });
            refreshGraph();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
            requestRebuild(); // 回滚画布到服务端名称
        }
    }, [refreshGraph, requestRebuild, t, warnBlocked]);

    /** 既有分组删除（2026-11-25）：有未保存修改先拦（免得草稿与删除后的结构对不上）；否则查 delete-check 后开确认弹框。 */
    const requestGroupDelete = useCallback(async (groupId: string) => {
        if (countDraftChanges(draftRef.current.getState()) > 0) {
            warnBlocked('caseManagement.mindmapEdit.groupDeleteUnsaved');
            return;
        }
        const current = graphRef.current;
        const group = current?.groups?.find((item) => item.id === groupId);
        if (!current || !group) return;
        const parent = group.parent_id ? current.groups?.find((item) => item.id === group.parent_id) : undefined;
        try {
            const check = await fetchCaseGroupDeleteCheck(groupId);
            setGroupDelete({ groupId, name: group.name, targetName: parent?.name ?? current.set.name, check });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    }, [warnBlocked]);
    const requestGroupDeleteRef = useRef(requestGroupDelete);
    requestGroupDeleteRef.current = requestGroupDelete;

    /** md 编辑态的画布操作 → 本地 ops 队列（§21.5）；只经 ref 取控制器，不随渲染重建。 */
    const handleMdOperation = useCallback((operation: Operation) => {
        const ctl = mdEditRef.current;
        const classify = (nodeId: string) => classifyMdNode(nodeId, ctl.tempKinds);
        const removeSubtree = (node: NodeObj) => {
            const cls = classify(node.id);
            if (cls.kind === 'case') ctl.deleteCase(cls.caseId);
            else if (cls.kind === 'group') ctl.deleteGroup(cls.groupId); // 服务端级联删其下用例
        };
        switch (operation.name) {
            case 'addChild':
            case 'insertSibling': {
                const obj = operation.obj as NodeObj;
                const parent = obj.parent;
                if (!parent) return;
                const parentChildIds = (parent.children ?? []).map((child) => child.id);
                const kind = decideMdNewNodeKind({
                    nodeId: obj.id,
                    parentId: parent.id,
                    siblingType: operation.name === 'insertSibling' ? operation.type : undefined,
                    parentChildIds,
                }, ctl.tempKinds);
                ctl.registerTemp(obj.id, kind);
                const parentCls = classify(parent.id);
                if (kind === 'group') {
                    ctl.addGroup(obj.id, obj.topic, parentCls.kind === 'group' ? parentCls.groupId : undefined, computeMdAfterGroupId(parentChildIds, obj.id, ctl.tempKinds));
                } else if (parentCls.kind === 'group') {
                    // 正文骨架照同分组既有用例的字段标签（qc-infra aacwNewCaseBody），没有参照留空由服务端补
                    const siblings = (mdSourceRef.current?.cases ?? []).filter((item) => item.group_id === parentCls.groupId).map((item) => item.raw ?? '');
                    ctl.addCase(obj.id, parentCls.groupId, obj.topic, computeMdAfterId(parentChildIds, obj.id, ctl.tempKinds), newCaseBody(siblings) || undefined);
                }
                return;
            }
            case 'finishEdit': {
                const obj = operation.obj as NodeObj;
                const cls = classify(obj.id);
                if (cls.kind === 'group') ctl.renameGroup(cls.groupId, obj.topic, graphRef.current?.groups?.find((group) => group.id === cls.groupId)?.name);
                else if (cls.kind === 'case') ctl.renameCase(cls.caseId, parseCaseTitleFromTopic(obj.topic), casesByIdRef.current.get(cls.caseId)?.data.title);
                else if (cls.kind === 'field') {
                    const meta = modelRef.current?.metaById.get(obj.id);
                    if (meta?.kind === 'field') mdActionsRef.current.applyField(cls.caseId, meta.mark, obj.topic === EMPTY_FIELD_TEXT ? '' : obj.topic);
                }
                return;
            }
            case 'removeNode':
                removeSubtree(operation.obj as NodeObj);
                return;
            case 'removeNodes':
                for (const obj of operation.objs as NodeObj[]) removeSubtree(obj);
                return;
            case 'moveNodeIn':
            case 'moveNodeBefore':
            case 'moveNodeAfter':
                if (!('objs' in operation)) return;
                for (const obj of operation.objs as NodeObj[]) {
                    const parent = obj.parent;
                    if (!parent) continue;
                    const cls = classify(obj.id);
                    const parentCls = classify(parent.id);
                    if (cls.kind === 'case' && parentCls.kind === 'group') {
                        const siblings = (parent.children ?? []).map((child) => child.id);
                        ctl.moveCase(cls.caseId, parentCls.groupId, computeMdAfterId(siblings, obj.id, ctl.tempKinds));
                    }
                }
                return;
            default:
        }
    }, []);

    const handleOperation = useCallback((operation: Operation, _instance: MindElixirInstance) => {
        if (operation.name === 'beginEdit') {
            // 行内编辑收尾：mind-elixir 只在改了字才发 finishEdit，没改 / Esc 也得把徽标状态行套回去；
            // 挂在编辑框 blur 上并延后一拍，让 mind-elixir 自己的 blur（写回 topic、发 finishEdit）先跑。
            const nodeId = operation.obj.id;
            instanceRef.current?.el.querySelector('#input-box')?.addEventListener('blur', () => {
                window.setTimeout(() => restoreCaseNodeViewRef.current(nodeId), 0);
            }, { once: true });
            return;
        }
        if (mdEditModeRef.current) {
            handleMdOperation(operation);
            return;
        }
        const controller = draftRef.current;
        const classify = (nodeId: string) => classifyDraftNode(nodeId, controller.getState());

        const removeSubtree = (node: NodeObj) => {
            for (const child of node.children ?? []) removeSubtree(child);
            const cls = classify(node.id);
            if (cls.kind === 'case') {
                const caseItem = casesByIdRef.current.get(cls.caseId);
                controller.dispatch({
                    type: 'deleteCase',
                    caseKey: cls.caseId,
                    isTemp: cls.isTemp,
                    baseVersion: caseItem?.case_version,
                    data: caseItem?.data,
                });
            } else if (cls.kind === 'group' && cls.isTemp) {
                controller.dispatch({ type: 'removeTempGroup', tempId: cls.groupId });
            }
        };

        const handleMoved = (objs: NodeObj[]) => {
            for (const obj of objs) {
                const parent = obj.parent;
                if (!parent) continue;
                const cls = classify(obj.id);
                const parentCls = classify(parent.id);
                const groupKey = groupKeyOfParent(parentCls);
                if (cls.kind === 'case' && cls.isTemp) {
                    controller.dispatch({ type: 'moveTempCase', tempId: cls.caseId, groupKey });
                } else if (cls.kind === 'case') {
                    const siblings = (parent.children ?? []).map((child) => child.id);
                    const afterId = computeCaseMoveAfterId(siblings, obj.id, controller.getState());
                    void performExistingCaseMove(cls.caseId, parentCls.kind === 'group' ? parentCls.groupId : '', afterId);
                } else if (cls.kind === 'group' && cls.isTemp) {
                    controller.dispatch({ type: 'moveTempGroup', tempId: cls.groupId, parentKey: groupKey });
                }
            }
        };

        switch (operation.name) {
            case 'addChild':
            case 'insertSibling': {
                const obj = operation.obj as NodeObj;
                const parent = obj.parent;
                if (!parent) return;
                const kind = decideNewNodeKind({
                    nodeId: obj.id,
                    parentId: parent.id,
                    siblingType: operation.name === 'insertSibling' ? operation.type : undefined,
                    parentChildIds: (parent.children ?? []).map((child) => child.id),
                }, controller.getState());
                const groupKey = groupKeyOfParent(classify(parent.id));
                if (kind === 'group') {
                    controller.dispatch({ type: 'createGroup', tempId: obj.id, name: obj.topic, parentKey: groupKey });
                } else {
                    controller.dispatch({ type: 'createCase', tempId: obj.id, groupKey, title: obj.topic });
                }
                return;
            }
            case 'finishEdit': {
                const obj = operation.obj as NodeObj;
                const cls = classify(obj.id);
                const state = controller.getState();
                if (cls.kind === 'case' && cls.isTemp) {
                    const op = state.ops[cls.caseId];
                    const title = obj.topic.trim();
                    if (op && title && title !== op.data.title) {
                        controller.dispatch({ type: 'updateCase', caseKey: cls.caseId, data: { ...op.data, title } });
                    }
                    return;
                }
                if (cls.kind === 'case') {
                    const caseItem = casesByIdRef.current.get(cls.caseId);
                    if (!caseItem) return;
                    const current = state.ops[cls.caseId]?.data ?? caseItem.data;
                    const title = parseCaseTitleFromTopic(obj.topic);
                    if (!title || title === current.title) return;
                    controller.dispatch({
                        type: 'updateCase',
                        caseKey: cls.caseId,
                        baseVersion: caseItem.case_version,
                        data: { ...current, title },
                        baseData: caseItem.data,
                    });
                    return;
                }
                if (cls.kind === 'group' && !cls.isTemp) {
                    void performExistingGroupRename(cls.groupId, obj.topic);
                    return;
                }
                if (cls.kind === 'group' && cls.isTemp) {
                    const name = obj.topic.trim();
                    if (name) controller.dispatch({ type: 'renameGroup', tempId: cls.groupId, name });
                }
                return;
            }
            case 'removeNode':
                removeSubtree(operation.obj as NodeObj);
                return;
            case 'removeNodes':
                for (const obj of operation.objs as NodeObj[]) removeSubtree(obj);
                return;
            case 'moveNodeIn':
            case 'moveNodeBefore':
            case 'moveNodeAfter':
                if ('objs' in operation) handleMoved(operation.objs as NodeObj[]);
                return;
            default:
                // beginEdit / reshapeNode（面板标题同步触发）等不进草稿
        }
    }, [handleMdOperation, performExistingCaseMove, performExistingGroupRename]);

    /** mind-elixir 对带自定义 HTML 的节点不开行内编辑（beginEdit 直接跳过）：开编辑前先退回纯文本，收尾由 restoreCaseNodeView 套回徽标/状态行。 */
    const stripNodeHtmlForEdit = useCallback((el?: Topic) => {
        const me = instanceRef.current;
        const topicEl = el ?? me?.currentNode;
        if (me && topicEl?.nodeObj.dangerouslySetInnerHTML) void me.reshapeNode(topicEl, { dangerouslySetInnerHTML: undefined });
    }, []);

    /** md 编辑态的操作前守卫：根不可改名、用例下不能加子节点、分组不能拖、用例不能拖到根下。 */
    /** mind-elixir 自己建节点（键盘 Tab / Enter）时的默认名按新节点类型给（分组 / 用例），不再漏出它的「新节点」 */
    const presetNewTopicName = useCallback((kind: 'case' | 'group') => {
        const me = instanceRef.current;
        if (me) me.newTopicName = t(kind === 'group' ? 'caseManagement.mindmapEdit.newGroupTopic' : 'caseManagement.mindmapEdit.newCaseTopic');
    }, [t]);

    const makeMdBefore = useCallback((): NonNullable<Options['before']> => {
        const classify = (nodeId: string) => classifyMdNode(nodeId, mdEditRef.current.tempKinds);
        const nodeOf = (el?: Topic): NodeObj | undefined => (el ?? instanceRef.current?.currentNode ?? undefined)?.nodeObj;
        const fieldMark = (nodeId: string): FieldMark | undefined => {
            const meta = modelRef.current?.metaById.get(nodeId);
            return meta?.kind === 'field' ? meta.mark : undefined;
        };
        const actions = () => mdActionsRef.current;
        const moveGuard = (from: Topic[], target?: NodeObj): boolean => {
            if (!target) return false;
            const targetCls = classify(target.id);
            if (targetCls.kind === 'case') return warnBlocked('caseManagement.mindmapEdit.blockMoveIntoCase');
            if (targetCls.kind === 'note') return warnBlocked('caseManagement.mindmap.blockNote');
            if (targetCls.kind === 'field') return warnBlocked('caseManagement.markdown.blockMoveField');
            for (const topicEl of from) {
                const cls = classify(topicEl.nodeObj.id);
                if (cls.kind === 'root') return false;
                if (cls.kind === 'note') return warnBlocked('caseManagement.mindmap.blockNote');
                if (cls.kind === 'field') return warnBlocked('caseManagement.markdown.blockMoveField');
                if (cls.kind === 'group') return warnBlocked('caseManagement.markdown.blockMoveGroup');
                if (targetCls.kind === 'root') return warnBlocked('caseManagement.markdown.blockMoveToRoot');
            }
            return true;
        };
        /** Alt+↑/↓（mind-elixir moveUp/DownNode）：步骤节点 → 上下移步骤；其它节点仍要求拖拽 */
        const stepMove = (el: Topic | undefined, dir: -1 | 1): boolean => {
            const node = nodeOf(el);
            if (!node) return false;
            const cls = classify(node.id);
            if (cls.kind === 'field' && cls.suffix.startsWith('s')) {
                actions().moveStep(cls.caseId, fieldMark(node.id)?.stepIndex ?? 0, dir);
                return false;
            }
            return warnBlocked('caseManagement.mindmapEdit.blockReorderKeys');
        };
        return {
            beginEdit: (el?: Topic) => {
                const node = nodeOf(el);
                if (!node) return false;
                const kind = classify(node.id).kind;
                if (kind === 'root') return warnBlocked('caseManagement.markdown.blockEditRoot');
                if (kind === 'note') return warnBlocked('caseManagement.mindmap.blockNote');
                stripNodeHtmlForEdit(el);
                return true;
            },
            // Tab（键位照 qc-infra）：用例的子节点 = 步骤；步骤节点 → 其后加步骤；其它字段没有子节点；分组走默认新建
            addChild: (el?: Topic) => {
                const node = nodeOf(el);
                if (!node) return false;
                const cls = classify(node.id);
                if (cls.kind === 'note') return warnBlocked('caseManagement.mindmap.blockNote');
                if (cls.kind === 'case') {
                    actions().addStep(cls.caseId, null);
                    return false;
                }
                if (cls.kind === 'field') {
                    if (cls.suffix.startsWith('s')) actions().addStep(cls.caseId, fieldMark(node.id)?.stepIndex ?? null);
                    else warnBlocked('caseManagement.markdown.blockFieldChild');
                    return false;
                }
                presetNewTopicName(predictMdNewNodeKind({ parentId: node.id }, mdEditRef.current.tempKinds));
                return true;
            },
            // Enter：步骤/预期 → 其后加步骤；前置/总预期 → 末尾加步骤；根没有同级
            insertSibling: (_type: 'before' | 'after', el?: Topic) => {
                const node = nodeOf(el);
                if (!node) return false;
                const cls = classify(node.id);
                if (cls.kind === 'root') return warnBlocked('caseManagement.markdown.ctxRootNoSibling');
                if (cls.kind === 'note') return warnBlocked('caseManagement.mindmap.blockNote');
                if (cls.kind === 'field') {
                    const mark = fieldMark(node.id);
                    actions().addStep(cls.caseId, mark && mark.stepIndex !== undefined ? mark.stepIndex : null);
                    return false;
                }
                if (node.parent) presetNewTopicName(predictMdNewNodeKind({ parentId: node.parent.id, referenceId: node.id }, mdEditRef.current.tempKinds));
                return true;
            },
            insertParent: () => warnBlocked('caseManagement.mindmapEdit.blockInsertParent'),
            copyNode: () => warnBlocked('caseManagement.mindmapEdit.blockCopy'),
            copyNodes: () => warnBlocked('caseManagement.mindmapEdit.blockCopy'),
            moveUpNode: (el?: Topic) => stepMove(el, -1),
            moveDownNode: (el?: Topic) => stepMove(el, 1),
            // Delete：步骤节点 → 删步骤；前置/预期 → 清空该字段；根不可删；用例/分组走默认删除
            removeNode: (el?: Topic) => {
                const node = nodeOf(el);
                if (!node) return false;
                if (!node.parent) return warnBlocked('caseManagement.markdown.ctxRootNoDelete');
                const cls = classify(node.id);
                if (cls.kind === 'note') return warnBlocked('caseManagement.mindmap.blockNote');
                if (cls.kind === 'field') {
                    const mark = fieldMark(node.id);
                    if (!mark) return false;
                    if (cls.suffix.startsWith('s')) actions().deleteStep(cls.caseId, mark.stepIndex ?? 0);
                    else actions().clearField(cls.caseId, mark);
                    return false;
                }
                return true;
            },
            removeNodes: (els: Topic[]) => {
                if (els.some((el) => classify(el.nodeObj.id).kind === 'note')) return warnBlocked('caseManagement.mindmap.blockNote');
                if (els.some((el) => classify(el.nodeObj.id).kind === 'field')) return warnBlocked('caseManagement.markdown.blockFieldChild');
                return els.every((el) => Boolean(el.nodeObj.parent));
            },
            moveNodeIn: (from: Topic[], to: Topic) => moveGuard(from, to?.nodeObj),
            moveNodeBefore: (from: Topic[], to: Topic) => moveGuard(from, to?.nodeObj?.parent),
            moveNodeAfter: (from: Topic[], to: Topic) => moveGuard(from, to?.nodeObj?.parent),
        };
    }, [presetNewTopicName, stripNodeHtmlForEdit, warnBlocked]);

    const makeBefore = useCallback((): NonNullable<Options['before']> => {
        if (mdEditModeRef.current) return makeMdBefore();
        const classify = (nodeId: string) => classifyDraftNode(nodeId, draftRef.current.getState());
        const nodeOf = (el?: Topic): NodeObj | undefined => (el ?? instanceRef.current?.currentNode ?? undefined)?.nodeObj;
        const existingGroupId = (nodeId: string): string | undefined => {
            const cls = classify(nodeId);
            return cls.kind === 'group' && !cls.isTemp ? cls.groupId : undefined;
        };
        const moveGuard = (from: Topic[], target?: NodeObj): boolean => {
            if (!target) return false;
            if (isNoteNodeId(target.id) || from.some((topicEl) => isNoteNodeId(topicEl.nodeObj.id))) return warnBlocked('caseManagement.mindmap.blockNote');
            const targetCls = classify(target.id);
            if (targetCls.kind === 'case') return warnBlocked('caseManagement.mindmapEdit.blockMoveIntoCase');
            for (const topicEl of from) {
                const cls = classify(topicEl.nodeObj.id);
                if (cls.kind === 'root') return false;
                if (cls.kind === 'group' && !cls.isTemp) return warnBlocked('caseManagement.mindmapEdit.blockMoveGroup');
                if (cls.kind === 'case' && !cls.isTemp && targetCls.kind === 'group' && targetCls.isTemp) {
                    return warnBlocked('caseManagement.mindmapEdit.blockMoveIntoTempGroup');
                }
            }
            return true;
        };
        return {
            beginEdit: (el?: Topic) => {
                const node = nodeOf(el);
                if (!node) return false;
                if (isNoteNodeId(node.id)) return warnBlocked('caseManagement.mindmap.blockNote');
                const cls = classify(node.id);
                if (cls.kind === 'case') {
                    stripNodeHtmlForEdit(el);
                    return true;
                }
                // 既有分组改名在 finishEdit 里立即调接口（2026-11-25）；临时分组改名进草稿
                if (cls.kind === 'group') return true;
                if (cls.kind === 'root') return warnBlocked('caseManagement.mindmapEdit.blockEditRoot');
                return false;
            },
            addChild: (el?: Topic) => {
                const node = nodeOf(el);
                if (!node) return false;
                if (isNoteNodeId(node.id)) return warnBlocked('caseManagement.mindmap.blockNote');
                if (classify(node.id).kind === 'case') return warnBlocked('caseManagement.mindmapEdit.blockChildOfCase');
                presetNewTopicName(predictNewNodeKind({ parentId: node.id }, draftRef.current.getState()));
                return true;
            },
            // Enter：mind-elixir 自己建同级节点，这里只按参照节点预设默认名（分组旁=分组、用例旁=用例）
            insertSibling: (_type: 'before' | 'after', el?: Topic) => {
                const node = nodeOf(el);
                if (node?.parent) presetNewTopicName(predictNewNodeKind({ parentId: node.parent.id, referenceId: node.id }, draftRef.current.getState()));
                return true;
            },
            insertParent: () => warnBlocked('caseManagement.mindmapEdit.blockInsertParent'),
            copyNode: () => warnBlocked('caseManagement.mindmapEdit.blockCopy'),
            copyNodes: () => warnBlocked('caseManagement.mindmapEdit.blockCopy'),
            moveUpNode: () => warnBlocked('caseManagement.mindmapEdit.blockReorderKeys'),
            moveDownNode: () => warnBlocked('caseManagement.mindmapEdit.blockReorderKeys'),
            removeNode: (el?: Topic) => {
                const node = nodeOf(el);
                if (!node || !node.parent) return false;
                if (isNoteNodeId(node.id)) return warnBlocked('caseManagement.mindmap.blockNote');
                // 既有分组：拦下画布删除，改走删除确认弹框（立即生效，2026-11-25）
                const groupId = existingGroupId(node.id);
                if (groupId) {
                    void requestGroupDeleteRef.current(groupId);
                    return false;
                }
                return true;
            },
            removeNodes: (els: Topic[]) => {
                if (els.some((el) => isNoteNodeId(el.nodeObj.id))) return warnBlocked('caseManagement.mindmap.blockNote');
                if (els.some((el) => !el.nodeObj.parent)) return false;
                if (els.some((el) => existingGroupId(el.nodeObj.id))) return warnBlocked('caseManagement.mindmapEdit.blockRemoveGroupMulti');
                return true;
            },
            moveNodeIn: (_from: Topic[], to: Topic) => moveGuard(_from, to?.nodeObj),
            moveNodeBefore: (_from: Topic[], to: Topic) => moveGuard(_from, to?.nodeObj?.parent),
            moveNodeAfter: (_from: Topic[], to: Topic) => moveGuard(_from, to?.nodeObj?.parent),
        };
    }, [presetNewTopicName, stripNodeHtmlForEdit, warnBlocked]);

    const drawerOpenRef = useRef(drawerOpen);
    drawerOpenRef.current = drawerOpen;

    const handleSelectNode = useCallback((nodeId: string, byClick: boolean) => {
        setSelectedNodeId(nodeId);
        if (!byClick) return;
        if (mdEditMode) {
            // md 编辑态：点用例节点（或其字段子节点）开原文编辑抽屉；抽屉已开（如在看评审）则保持当前 tab
            const kind = classifyMdNode(nodeId, mdEditRef.current.tempKinds).kind;
            if (kind === 'case' || kind === 'field') {
                if (!drawerOpenRef.current) setDrawerTab('edit');
                setDrawerOpen(true);
            }
            return;
        }
        if (editMode) {
            const cls = classifyDraftNode(nodeId, draftRef.current.getState());
            if (cls.kind === 'case') {
                // 点击用例节点打开抽屉；抽屉已开（如评审打标中）则保持当前 tab
                if (!drawerOpenRef.current) setDrawerTab('edit');
                setDrawerOpen(true);
            }
        } else if (model) {
            const caseItem = findCaseByNodeId(model, nodeId);
            if (caseItem) setSelectedCase(caseItem);
        }
    }, [editMode, mdEditMode, model]);


    /** 实例重建后：同步缩放标签、恢复选中、重算层级档位高亮 */
    const handleCanvasReady = useCallback((me: MindElixirInstance) => {
        const anchor = viewAnchorRef.current;
        viewAnchorRef.current = null;
        setLevelTick((tick) => tick + 1);
        const wanted = selectedNodeIdRef.current;
        const el = wanted ? me.el.querySelector(`me-tpc[data-nodeid="me${wanted}"]`) as Topic | null : null;
        if (el) {
            me.selectNode(el);
            if (anchor?.nodeId === wanted) {
                // 标状态后的重建：按原缩放把选中节点摆回原屏幕位置。先关掉画布 0.3s 的缩放动画，否则量到的是动画起点
                me.map.style.transition = 'none';
                me.scale(anchor.scale);
                const rect = el.getBoundingClientRect();
                me.container.scrollLeft += rect.left - anchor.left;
                me.container.scrollTop += rect.top - anchor.top;
                requestAnimationFrame(() => {
                    me.map.style.transition = '';
                });
            }
        }
        setZoomPercent(Math.round((me.scaleVal || 1) * 100));
    }, []);
    const handleExpandChange = useCallback(() => {
        captureExpandState();
        setLevelTick((tick) => tick + 1);
    }, [captureExpandState]);
    const contextMenuRef = useRef<(nodeId: string, x: number, y: number) => void>(() => undefined);

    const hooksRef = useRef<CanvasHooks>({
        newTopicName: t('caseManagement.mindmapEdit.newNodeTopic'),
        onSelectNode: handleSelectNode,
        onOperation: handleOperation,
        makeBefore,
    });
    hooksRef.current = {
        newTopicName: t('caseManagement.mindmapEdit.newNodeTopic'),
        onSelectNode: handleSelectNode,
        onOperation: handleOperation,
        makeBefore,
        onReady: handleCanvasReady,
        onExpandChange: handleExpandChange,
        onContextMenu: mdEditMode ? (nodeId, x, y) => contextMenuRef.current(nodeId, x, y) : undefined,
    };

    // ===== 节点定位 / 搜索 / 工具栏 =====

    // 不用 MindElixir.E：它的 querySelector 属性值未加引号，id 里有冒号之类的字符会抛（节点 id 现已只用 `__` 分隔，这里仍走带引号的查询）
    // SyntaxError 导致查找永远失败（面板改标题不回写画布的根因，TC_M05_011）。
    const findTopicEl = useCallback((candidateIds: string[]): Topic | null => {
        const root = instanceRef.current?.el;
        if (!root) return null;
        for (const id of candidateIds) {
            const el = root.querySelector(`me-tpc[data-nodeid="me${id}"]`);
            if (el) return el as Topic;
        }
        return null;
    }, []);

    /** 展开祖先分组后选中节点并滚到视口中心（TC_M05_007/008）。 */
    const locateNode = useCallback((nodeId: string): boolean => {
        const me = instanceRef.current;
        if (!me) return false;
        if (model) {
            for (const ancestorId of findNodeAncestorIds(model, nodeId)) {
                const ancestorEl = findTopicEl([ancestorId]);
                if (ancestorEl && ancestorEl.nodeObj.expanded === false) me.expandNode(ancestorEl, true);
            }
        }
        const target = findTopicEl([nodeId]);
        if (!target) return false;
        me.selectNode(target);
        target.scrollIntoView({ block: 'center', inline: 'center' });
        return true;
    }, [findTopicEl, model]);

    const handleLocateSelected = () => {
        if (!selectedNodeId || !locateNode(selectedNodeId)) {
            showNotification({ type: 'warning', message: t('caseManagement.mindmapEdit.selectNodeFirst') });
        }
    };

    const debouncedNodeSearch = useDebounce(nodeSearch.trim(), { wait: 300 });
    const searchHits = useMemo(
        () => (model && debouncedNodeSearch ? searchCaseMindNodes(model, debouncedNodeSearch) : []),
        [debouncedNodeSearch, model],
    );
    const lastLocatedSearchRef = useRef('');
    useEffect(() => {
        // 仅关键字变化时定位第一个匹配（画布重建不重新跳转）；Enter 轮转后续匹配
        if (debouncedNodeSearch === lastLocatedSearchRef.current) return;
        lastLocatedSearchRef.current = debouncedNodeSearch;
        setSearchCursor(0);
        if (searchHits.length > 0) {
            locateNode(searchHits[0].nodeId);
        } else {
            // 无匹配或清空：清除上一次搜索定位留下的节点选中/高亮（TC_M05_008）
            instanceRef.current?.unselectNode();
        }
    }, [debouncedNodeSearch, locateNode, searchHits]);
    const handleSearchEnter = () => {
        if (searchHits.length === 0) return;
        const next = (searchCursor + 1) % searchHits.length;
        setSearchCursor(next);
        locateNode(searchHits[next].nodeId);
    };

    /** 工具栏/起步卡片新建的节点自动进入标题编辑态（TC_M05_009）。 */
    const beginEditNode = useCallback((nodeId: string) => {
        const me = instanceRef.current;
        if (!me) return;
        const el = findTopicEl([nodeId]);
        if (el) void me.beginEdit(el);
    }, [findTopicEl]);

    /** 行内编辑收尾：按最新数据把用例节点的徽标/状态行套回去（开编辑前已退成纯文本，见 stripNodeHtmlForEdit）。 */
    const restoreCaseNodeView = useCallback((nodeId: string) => {
        const me = instanceRef.current;
        const el = findTopicEl([nodeId]);
        if (!me || !el) return;
        const md = mdEditModeRef.current;
        const cls = md ? classifyMdNode(nodeId, mdEditRef.current.tempKinds) : classifyDraftNode(nodeId, draftRef.current.getState());
        if (cls.kind !== 'case' || cls.isTemp) return;
        const base = (md ? mdSourceRef.current?.cases?.find((item) => item.id === cls.caseId) : undefined) ?? casesByIdRef.current.get(cls.caseId);
        if (!base) return;
        const topic = el.nodeObj.topic;
        const data = md
            ? { ...base.data, title: topic }
            : { ...(draftRef.current.getState().ops[cls.caseId]?.data ?? base.data), title: parseCaseTitleFromTopic(topic) };
        const view = buildCaseMindNode({ ...base, data }, !isMarkdown, draftLabelRef.current, reviewMarksRef.current.get(base.id));
        void me.reshapeNode(el, { topic: view.topic, tags: view.tags ?? [], dangerouslySetInnerHTML: view.dangerouslySetInnerHTML });
    }, [findTopicEl, isMarkdown]);
    restoreCaseNodeViewRef.current = restoreCaseNodeView;

    // 评审标记变化（打标 / 撤回 / 刷新）→ 只就地重画变化了的用例节点角标，画布不重建
    const prevReviewMarksRef = useRef<ReadonlyMap<string, string>>(new Map());
    useEffect(() => {
        const prev = prevReviewMarksRef.current;
        prevReviewMarksRef.current = reviewMarks;
        const me = instanceRef.current;
        if (!me || !editMode) return;
        const changed = new Set<string>();
        for (const [caseId, mark] of reviewMarks) if (prev.get(caseId) !== mark) changed.add(caseId);
        for (const caseId of prev.keys()) if (!reviewMarks.has(caseId)) changed.add(caseId);
        for (const caseId of changed) {
            const caseItem = casesByIdRef.current.get(caseId);
            const el = findTopicEl([caseNodeId(caseId)]);
            if (!caseItem || !el) continue;
            const data = draftRef.current.getState().ops[caseId]?.data ?? caseItem.data;
            const view = buildCaseMindNode({ ...caseItem, data }, true, draftLabelRef.current, reviewMarks.get(caseId));
            void me.reshapeNode(el, { topic: view.topic, tags: view.tags ?? [], dangerouslySetInnerHTML: view.dangerouslySetInnerHTML });
        }
    }, [editMode, findTopicEl, reviewMarks]);

    /** 两种编辑态共用的节点分类：md 编辑态按图谱 id 前缀，结构化编辑态按草稿状态。 */
    const classifyAny = (nodeId: string) => (mdEditMode
        ? classifyMdNode(nodeId, mdEdit.tempKinds)
        : classifyDraftNode(nodeId, draftRef.current.getState()));

    const addCaseNode = (targetEl?: Topic) => {
        const me = instanceRef.current;
        if (!me) return;
        // 没选节点时落到根节点（空集合起步时根节点被卡片挡住、用户看不到）
        const target = targetEl ?? me.currentNode ?? findTopicEl([CASE_MIND_ROOT_ID]);
        if (!target) {
            showNotification({ type: 'warning', message: t('caseManagement.mindmapEdit.selectNodeFirst') });
            return;
        }
        const cls = classifyAny(target.nodeObj.id);
        if (cls.kind === 'note') {
            showNotification({ type: 'warning', message: t('caseManagement.mindmap.blockNote') });
            return;
        }
        const node: NodeObj = { id: makeTempNodeId(TEMP_CASE_NODE_PREFIX), topic: t('caseManagement.mindmapEdit.newCaseTopic'), children: [] };
        if (cls.kind === 'root') {
            // 用例必须放在分组下：根上「新增用例」先建一个分组，再把用例建在它下面
            const groupNode: NodeObj = { id: makeTempNodeId(TEMP_GROUP_NODE_PREFIX), topic: t('caseManagement.mindmapEdit.newGroupTopic'), children: [] };
            void Promise.resolve(me.addChild(target, groupNode)).then(() => {
                const groupEl = findTopicEl([groupNode.id]);
                if (!groupEl) return undefined;
                return Promise.resolve(me.addChild(groupEl, node)).then(() => beginEditNode(node.id));
            });
            return;
        }
        // 运行时实际同步完成（类型标注为 Promise），Promise.resolve 统一兜底
        void Promise.resolve(cls.kind === 'case'
            ? me.insertSibling('after', target, node)
            : me.addChild(target, node)).then(() => beginEditNode(node.id));
    };

    const addGroupNode = (targetEl?: Topic, mode: 'child' | 'sibling' = 'child') => {
        const me = instanceRef.current;
        if (!me) return;
        const target = targetEl ?? me.currentNode;
        const cls = target ? classifyAny(target.nodeObj.id) : null;
        if (!target || !cls || cls.kind === 'case' || cls.kind === 'note') {
            showNotification({ type: 'warning', message: t('caseManagement.mindmapEdit.selectGroupFirst') });
            return;
        }
        if (mdEditMode && cls.kind === 'group' && !cls.isTemp && cls.groupId.includes('-')) {
            // md 方言只有两级分组（## / ###）：三级分组下不能再建子分组
            showNotification({ type: 'warning', message: t('caseManagement.markdown.blockGroupDepth') });
            return;
        }
        const node: NodeObj = { id: makeTempNodeId(TEMP_GROUP_NODE_PREFIX), topic: t('caseManagement.mindmapEdit.newGroupTopic'), children: [] };
        void Promise.resolve(mode === 'sibling' && cls.kind === 'group' ? me.insertSibling('after', target, node) : me.addChild(target, node)).then(() => beginEditNode(node.id));
    };

    // ===== 编辑面板选中态 =====

    const editSelection = useMemo<CaseEditSelection | null>(() => {
        if (!editMode || !selectedNodeId) return null;
        const state = draft.state;
        const cls = classifyDraftNode(selectedNodeId, state);
        if (cls.kind !== 'case') return null;
        if (cls.isTemp) {
            const op = state.ops[cls.caseId];
            if (!op) return null;
            return { key: cls.caseId, isTemp: true, data: op.data, displayNo: 0, lifecycle: 'DRAFT' };
        }
        const caseItem = casesById.get(cls.caseId);
        if (!caseItem) return null;
        const op = state.ops[cls.caseId];
        if (op?.op === 'DELETE') return null;
        return {
            key: cls.caseId,
            isTemp: false,
            data: op?.data ?? caseItem.data,
            displayNo: caseItem.display_no,
            lifecycle: caseItem.lifecycle,
            baseVersion: op?.base_version ?? caseItem.case_version,
        };
    }, [casesById, draft.state, editMode, selectedNodeId]);

    const handleEditChange = (selection: CaseEditSelection, data: CaseData) => {
        draft.dispatch({ type: 'updateCase', caseKey: selection.key, baseVersion: selection.baseVersion, data, baseData: casesByIdRef.current.get(selection.key)?.data });
        const viewChanged = data.title !== selection.data.title
            || data.level !== selection.data.level
            || data.test_type !== selection.data.test_type;
        if (viewChanged) {
            // 标题/徽标改动同步到画布节点（reshapeNode 触发的 operation 不进草稿）
            const me = instanceRef.current;
            if (!me) return;
            const el = findTopicEl(selection.isTemp ? [selection.key, caseNodeId(selection.key)] : [caseNodeId(selection.key)]);
            if (!el) return;
            if (selection.isTemp) {
                void me.reshapeNode(el, { topic: data.title });
            } else {
                const caseItem = casesByIdRef.current.get(selection.key);
                if (!caseItem) return;
                const view = buildCaseMindNode({ ...caseItem, data }, true, draftLabelRef.current, reviewMarksRef.current.get(caseItem.id));
                void me.reshapeNode(el, {
                    topic: view.topic,
                    tags: view.tags ?? [],
                    ...(view.dangerouslySetInnerHTML ? { dangerouslySetInnerHTML: view.dangerouslySetInnerHTML } : {}),
                });
            }
        }
    };

    // ===== md 集合：选中态 / 应用正文 / 保存 / 放弃 / 回滚（§21.5） =====

    const mdSelection = useMemo<MdEditSelection | null>(() => {
        if (!mdEditMode || !selectedNodeId) return null;
        void mdEdit.count; // 队列变化时重算回显
        const raw = classifyMdNode(selectedNodeId, mdEdit.tempKinds);
        if (raw.kind !== 'case' && raw.kind !== 'field') return null;
        // 字段子节点归到所属用例；临时用例的字段节点 id 也带临时 id
        const cls = raw.kind === 'field' ? classifyMdNode(caseNodeId(raw.caseId), mdEdit.tempKinds) : raw;
        if (cls.kind !== 'case') return null;
        const pending = mdEdit.pendingCase(cls.caseId);
        if (cls.isTemp) return { key: cls.caseId, isTemp: true, title: pending?.title ?? '', raw: pending?.raw ?? '' };
        const caseItem = casesById.get(cls.caseId);
        if (!caseItem) return null;
        return {
            key: cls.caseId,
            isTemp: false,
            externalId: caseItem.external_id,
            title: pending?.title ?? caseItem.data.title,
            raw: pending?.raw ?? caseItem.raw ?? '',
        };
    }, [casesById, mdEdit, mdEditMode, selectedNodeId]);
    /** md 评审 tab 的当前用例：与编辑 tab 同一份选中，状态按正文现值（含待保存修改）；看 md 原文时画布不在页面上，不给标 */
    const mdReviewCase: CaseMarkdownReviewTarget | null = mdSelection && !showDocument
        ? { externalId: mdSelection.externalId, title: mdSelection.title, status: caseStatusName(fieldValue(parseFields(mdSelection.raw), CASE_STATUS_FIELD)) }
        : null;

    // ===== md 集合：字段级编辑动作（照 qc-infra aacwStepEdit / bufSetCaseStatus / bufSetCasePrio / bufMoveCaseToModule） =====

    /** 当前（含待保存修改）的用例标题与正文 */
    const mdCaseNow = useCallback((caseId: string): { title: string; raw: string } => {
        const pending = mdEditRef.current.pendingCase(caseId);
        const caseItem = casesByIdRef.current.get(caseId);
        return { title: pending?.title ?? caseItem?.data.title ?? '', raw: pending?.raw ?? caseItem?.raw ?? '' };
    }, []);

    /** 记一条改正文的 op 并重建画布；expandCase 时让该用例节点展开（新加的步骤才看得见）。正文没变返回 false */
    const commitMdRaw = useCallback((caseId: string, raw: string, messageKey: string, expandCase = false): boolean => {
        const now = mdCaseNow(caseId);
        if (raw === now.raw) return false;
        if (expandCase) expandMemoryRef.current.set(caseNodeId(caseId), true);
        mdEditRef.current.editCase(caseId, now.title, raw);
        requestRebuild();
        showNotification({ type: 'success', message: t(messageKey) });
        return true;
    }, [mdCaseNow, requestRebuild, t]);

    const mdAddStep = useCallback((caseId: string, afterIndex: number | null) => {
        const out = applyStepOp(mdCaseNow(caseId).raw, 'insert', afterIndex, 0);
        if (out == null || out === ONLY_ONE_STEP) {
            showNotification({ type: 'warning', message: t('caseManagement.markdown.stepNoSteps') });
            return;
        }
        commitMdRaw(caseId, out, 'caseManagement.markdown.stepAdded', true);
    }, [commitMdRaw, mdCaseNow, t]);
    const mdDeleteStep = useCallback((caseId: string, index: number) => {
        const out = applyStepOp(mdCaseNow(caseId).raw, 'delete', index, 0);
        if (out === ONLY_ONE_STEP) {
            showNotification({ type: 'warning', message: t('caseManagement.markdown.stepOnlyOne') });
            return;
        }
        if (out == null) {
            showNotification({ type: 'warning', message: t('caseManagement.markdown.stepNoSteps') });
            return;
        }
        commitMdRaw(caseId, out, 'caseManagement.markdown.stepDeleted', true);
    }, [commitMdRaw, mdCaseNow, t]);
    const mdMoveStep = useCallback((caseId: string, index: number, dir: -1 | 1) => {
        const out = applyStepOp(mdCaseNow(caseId).raw, 'move', index, dir);
        if (out == null || out === ONLY_ONE_STEP) return; // 越界：不动
        commitMdRaw(caseId, out, 'caseManagement.markdown.stepMoved', true);
    }, [commitMdRaw, mdCaseNow]);
    const mdClearField = useCallback((caseId: string, mark: FieldMark) => {
        commitMdRaw(caseId, applyFieldEdit(mdCaseNow(caseId).raw, mark, ''), 'caseManagement.markdown.fieldCleared', true);
    }, [commitMdRaw, mdCaseNow]);
    /** 就地编辑字段节点回写正文：画布已显示新值，只记 op 不重建 */
    const mdApplyField = useCallback((caseId: string, mark: FieldMark, value: string) => {
        const now = mdCaseNow(caseId);
        const next = applyFieldEdit(now.raw, mark, value);
        if (next !== now.raw) mdEditRef.current.editCase(caseId, now.title, next);
    }, [mdCaseNow]);
    mdActionsRef.current = { addStep: mdAddStep, deleteStep: mdDeleteStep, moveStep: mdMoveStep, clearField: mdClearField, applyField: mdApplyField };

    const mdSetStatus = (caseId: string, name: string | null) => {
        const def = name ? CASE_STATUS.find((item) => item.name === name) ?? null : null;
        const me = instanceRef.current;
        const nodeId = selectedNodeIdRef.current;
        const rect = me && nodeId ? me.el.querySelector(`me-tpc[data-nodeid="me${nodeId}"]`)?.getBoundingClientRect() : undefined;
        if (commitMdRaw(caseId, writeStatusLine(mdCaseNow(caseId).raw, def), 'caseManagement.markdown.applied') && me && rect) {
            // 逐条标时视口不跳：重建后在 handleCanvasReady 摆回
            viewAnchorRef.current = { nodeId, left: rect.left, top: rect.top, scale: me.scaleVal || 1 };
        }
    };
    const mdSetPrio = (caseId: string, name: string | null) => {
        const raw = mdCaseNow(caseId).raw;
        commitMdRaw(caseId, name ? applyFieldEdit(raw, { field: '优先级' }, name) : removeField(raw, '优先级'), 'caseManagement.markdown.applied');
    };
    const mdMoveCaseToGroup = (caseId: string, groupId: string) => {
        const source = mdSourceRef.current;
        const group = (source?.groups ?? []).find((item) => item.id === groupId);
        if (!group) return;
        const inGroup = (source?.cases ?? []).filter((item) => item.group_id === groupId && item.id !== caseId).sort((a, b) => (a.sort_key < b.sort_key ? -1 : a.sort_key > b.sort_key ? 1 : 0));
        mdEditRef.current.moveCase(caseId, groupId, inGroup[inGroup.length - 1]?.id);
        requestRebuild();
        showNotification({ type: 'success', message: t('caseManagement.markdown.moved', { name: group.name }) });
    };

    // ===== md 集合：右键菜单（照 qc-infra openNodeContextMenu，按节点类型列合法操作） =====
    const openMdContextMenu = (nodeId: string, x: number, y: number) => {
        const me = instanceRef.current;
        if (!me || !nodeId) {
            setCtxMenu(null);
            return;
        }
        const el = findTopicEl([nodeId]);
        if (!el) return;
        me.selectNode(el);
        const cls = classifyMdNode(nodeId, mdEdit.tempKinds);
        const items: CaseMindContextItem[] = [];
        const label = (key: string) => t(`caseManagement.markdown.${key}`);
        if (cls.kind === 'root') {
            items.push({ key: 'add-top', label: label('ctxAddTopGroup'), onClick: () => addGroupNode(el) });
        } else if (cls.kind === 'group') {
            const hasCases = (mdSourceRef.current?.cases ?? []).some((item) => item.group_id === cls.groupId);
            items.push(
                { key: 'rename', label: label('ctxRenameGroup'), onClick: () => beginEditNode(nodeId) },
                {
                    key: 'add-child',
                    label: label('ctxAddChildGroup'),
                    onClick: () => {
                        if (hasCases) showNotification({ type: 'warning', message: label('blockGroupHasCases') });
                        else addGroupNode(el);
                    },
                },
                { key: 'add-sibling', label: label('ctxAddSiblingGroup'), onClick: () => addGroupNode(el, 'sibling') },
                { key: 'add-case', label: label('ctxAddCaseUnderGroup'), onClick: () => addCaseNode(el) },
                { key: 'delete', label: label('ctxDeleteGroup'), onClick: () => void me.removeNode(el) },
            );
        } else if (cls.kind === 'case') {
            const currentStatus = caseStatusName((mdSourceRef.current?.cases ?? []).find((item) => item.id === cls.caseId)?.data.custom_fields?.[CASE_STATUS_FIELD]);
            const currentPrio = normalizePriority((mdSourceRef.current?.cases ?? []).find((item) => item.id === cls.caseId)?.data.level);
            const groupsFlat: CaseMindContextItem[] = [];
            const source = mdSourceRef.current;
            const byParent = new Map<string, NonNullable<CaseMindmapSource['groups']>>();
            for (const group of source?.groups ?? []) {
                const key = group.parent_id ?? '';
                byParent.set(key, [...(byParent.get(key) ?? []), group]);
            }
            const currentGroup = source?.cases?.find((item) => item.id === cls.caseId)?.group_id;
            const walkGroups = (parentId: string, depth: number) => {
                for (const group of [...(byParent.get(parentId) ?? [])].sort((a, b) => (a.sort_key < b.sort_key ? -1 : a.sort_key > b.sort_key ? 1 : 0))) {
                    if (group.id !== currentGroup) {
                        groupsFlat.push({ key: group.id, label: `${'　'.repeat(depth)}· ${group.name}`, onClick: () => mdMoveCaseToGroup(cls.caseId, group.id) });
                    }
                    walkGroups(group.id, depth + 1);
                }
            };
            walkGroups('', 0);
            items.push(
                { key: 'edit-title', label: label('ctxEditTitle'), onClick: () => beginEditNode(nodeId) },
                { key: 'add-sibling', label: label('ctxAddSiblingCase'), onClick: () => addCaseNode(el) },
                { key: 'add-step', label: label('ctxAddStep'), onClick: () => mdAddStep(cls.caseId, null) },
                {
                    key: 'status',
                    label: label('ctxSetStatus'),
                    submenu: {
                        header: label('statusSet'),
                        items: [
                            ...CASE_STATUS_MENU.map((def) => ({ key: def.name, label: `${def.icon} ${def.name}`, color: def.color, checked: def.name === currentStatus, onClick: () => mdSetStatus(cls.caseId, def.name) })),
                            { key: 'clear', label: `🗑 ${label('statusClear')}`, onClick: () => mdSetStatus(cls.caseId, null) },
                        ],
                    },
                },
                {
                    key: 'prio',
                    label: label('ctxSetPrio'),
                    submenu: {
                        header: label('prioSet'),
                        items: [
                            ...CASE_PRIO.map((def) => ({ key: def.name, label: `${def.name} ${def.label}`, checked: def.name === currentPrio, onClick: () => mdSetPrio(cls.caseId, def.name) })),
                            { key: 'clear', label: `🗑 ${label('prioClear')}`, onClick: () => mdSetPrio(cls.caseId, null) },
                        ],
                    },
                },
                { key: 'move', label: label('ctxMoveTo'), submenu: { header: label('moveTo'), items: groupsFlat }, disabled: groupsFlat.length === 0 },
                { key: 'delete', label: label('ctxDeleteCase'), onClick: () => void me.removeNode(el) },
            );
        } else if (cls.kind === 'field') {
            const meta = modelRef.current?.metaById.get(nodeId);
            const mark = meta?.kind === 'field' ? meta.mark : undefined;
            items.push({ key: 'edit', label: label('ctxEditField'), onClick: () => beginEditNode(nodeId) });
            if (cls.suffix.startsWith('s') && mark) {
                const index = mark.stepIndex ?? 0;
                items.push(
                    { key: 'add-after', label: label('ctxAddStepAfter'), onClick: () => mdAddStep(cls.caseId, index) },
                    { key: 'up', label: label('ctxMoveUp'), onClick: () => mdMoveStep(cls.caseId, index, -1) },
                    { key: 'down', label: label('ctxMoveDown'), onClick: () => mdMoveStep(cls.caseId, index, 1) },
                    { key: 'delete-step', label: label('ctxDeleteStep'), onClick: () => mdDeleteStep(cls.caseId, index) },
                );
            } else if (mark) {
                items.push({ key: 'clear', label: label('ctxClearField'), onClick: () => mdClearField(cls.caseId, mark) });
            }
            const caseEl = findTopicEl([caseNodeId(cls.caseId), cls.caseId]);
            if (caseEl) items.push({ key: 'delete-case', label: label('ctxDeleteCase'), onClick: () => void me.removeNode(caseEl) });
        } else {
            return;
        }
        setCtxMenu({ x, y, items });
    };
    contextMenuRef.current = openMdContextMenu;

    // ===== 视图条：层级 / 回到顶部 / 缩放 / 全屏 / 撤销重做 =====
    const levels = useMemo<LevelTarget[]>(() => {
        void levelTick;
        const me = instanceRef.current;
        if (!model) return [];
        return levelTargets(model.metaById, me?.nodeData ?? model.nodeData);
    }, [levelTick, model]);
    const activeLevel = useMemo<LevelTarget | null>(() => {
        void levelTick;
        const me = instanceRef.current;
        if (!model) return null;
        return currentLevel(model.metaById, me?.nodeData ?? model.nodeData);
    }, [levelTick, model]);
    const syncZoom = () => {
        const me = instanceRef.current;
        if (me) setZoomPercent(Math.round((me.scaleVal || 1) * 100));
    };
    /** 切层级档；给了 focusNodeId 就把该节点定位到视野中（评审 tab 切档时留住选中的用例），否则回到顶部 */
    const handleLevel = (target: LevelTarget, focusNodeId?: string) => {
        const me = instanceRef.current;
        if (!me || !model) return;
        applyLevel(model.metaById, me.nodeData, target);
        me.refresh();
        captureExpandState();
        setLevelTick((tick) => tick + 1);
        if (focusNodeId && locateNode(focusNodeId)) return;
        mindBackTop(me, syncZoom);
    };
    const handleBackTop = () => {
        const me = instanceRef.current;
        if (me) mindBackTop(me, syncZoom);
    };
    /** 单步缩放：放大 ×1.5、缩小 ÷1.5 成对，一加一减回到原比例（见 mindZoom.ts） */
    const zoomStep = (direction: 1 | -1) => {
        const me = instanceRef.current;
        if (!me) return;
        mindZoomAt(me, mindZoomStepScale(me.scaleVal || 1, direction));
        syncZoom();
    };
    const handleZoomReset = () => {
        const me = instanceRef.current;
        if (!me) return;
        me.scale(1);
        me.toCenter();
        syncZoom();
    };
    const handleUndo = () => {
        captureExpandState();
        if (!mdEditRef.current.undo()) showNotification({ type: 'warning', message: t('caseManagement.markdown.undoNothing') });
    };
    const handleRedo = () => {
        captureExpandState();
        if (!mdEditRef.current.redo()) showNotification({ type: 'warning', message: t('caseManagement.markdown.redoNothing') });
    };
    const handleUndoRef = useRef({ undo: handleUndo, redo: handleRedo, zoomStep, backTop: handleBackTop, reset: handleZoomReset });
    handleUndoRef.current = { undo: handleUndo, redo: handleRedo, zoomStep, backTop: handleBackTop, reset: handleZoomReset };

    /** 保存前改动汇总（照 qc-infra openSaveConfirm 的分组清单） */
    const mdSaveSummary = useMemo(() => {
        void mdEdit.count;
        const ops = mdEditRef.current.getOps();
        const groupName = (id?: string) => (mdSource?.groups ?? []).find((group) => group.id === id)?.name ?? id ?? '';
        const originalGroupName = (id?: string) => (graph?.groups ?? []).find((group) => group.id === id)?.name ?? id ?? '';
        const caseLabel = (id?: string) => {
            const caseItem = casesById.get(id ?? '');
            return caseItem?.external_id || caseItem?.data.title || id || '';
        };
        return [
            { key: 'summaryAddCase', items: ops.filter((op) => op.op === 'add_case').map((op) => op.title ?? '') },
            { key: 'summaryDeleteCase', items: ops.filter((op) => op.op === 'delete_case').map((op) => caseLabel(op.case_id)) },
            { key: 'summaryEditCase', items: ops.filter((op) => op.op === 'edit_case').map((op) => caseLabel(op.case_id)) },
            { key: 'summaryRenameCase', items: ops.filter((op) => op.op === 'rename_case').map((op) => `${caseLabel(op.case_id)} → ${op.title ?? ''}`) },
            { key: 'summaryMoveCase', items: ops.filter((op) => op.op === 'move_case').map((op) => `${caseLabel(op.case_id)} → ${groupName(op.group_id)}`) },
            { key: 'summaryRenameGroup', items: ops.filter((op) => op.op === 'rename_group').map((op) => `${originalGroupName(op.group_id)} → ${op.name ?? ''}`) },
            { key: 'summaryAddGroup', items: ops.filter((op) => op.op === 'add_group').map((op) => op.name ?? '') },
            { key: 'summaryDeleteGroup', items: ops.filter((op) => op.op === 'delete_group').map((op) => originalGroupName(op.group_id)) },
        ].filter((row) => row.items.length > 0);
    }, [casesById, graph, mdEdit.count, mdSource]);

    // 正文里出现标题行的校验在 CaseMarkdownEditPanel 里做（错误显示在文本框下方），到这里的内容已通过
    const handleMdApply = (selection: MdEditSelection, title: string, raw: string) => {
        mdEdit.editCase(selection.key, title, raw);
        showNotification({ type: 'success', message: t('caseManagement.markdown.applied') });
        const me = instanceRef.current;
        if (!me) return;
        const el = findTopicEl(selection.isTemp ? [selection.key] : [caseNodeId(selection.key)]);
        if (!el) return;
        const nextTitle = title.trim() || selection.title;
        if (selection.isTemp) {
            void me.reshapeNode(el, { topic: nextTitle });
            return;
        }
        const caseItem = casesByIdRef.current.get(selection.key);
        if (!caseItem) return;
        const view = buildCaseMindNode({ ...caseItem, data: { ...caseItem.data, title: nextTitle } }, !isMarkdown, draftLabelRef.current, reviewMarksRef.current.get(caseItem.id));
        void me.reshapeNode(el, {
            topic: view.topic,
            tags: view.tags ?? [],
            ...(view.dangerouslySetInnerHTML ? { dangerouslySetInnerHTML: view.dangerouslySetInnerHTML } : {}),
        });
    };

    const handleMdSave = useCallback(async () => {
        const ctl = mdEditRef.current;
        if (!setId || mdSaving) return;
        if (ctl.count === 0) {
            showNotification({ type: 'information', message: t('caseManagement.markdown.saveNoChanges') });
            return;
        }
        setMdSaving(true);
        try {
            const result = await applyCaseMarkdownOps(setId, { base_version: graph?.set.markdown_version ?? 0, ops: ctl.getOps() });
            ctl.reset();
            setDrawerOpen(false);
            setSelectedNodeId('');
            showNotification({
                type: 'success',
                message: t('caseManagement.markdown.saveSuccess', { version: result.markdown_version, count: result.case_count }),
            });
            const renamed = Object.entries(result.renamed ?? {});
            if (renamed.length > 0) {
                showNotification({
                    type: 'information',
                    message: t('caseManagement.markdown.renamedNotice', {
                        count: renamed.length,
                        list: renamed.slice(0, 3).map(([from, to]) => `${from} → ${to}`).join('，') + (renamed.length > 3 ? '…' : ''),
                    }),
                });
            }
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph', setId] });
            void queryClient.invalidateQueries({ queryKey: caseQueryKeys.versions(setId) });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        } catch (error) {
            const message = getApiErrorCode(error) === 'CASE_MARKDOWN_VERSION_CONFLICT'
                ? t('caseManagement.markdown.saveConflict')
                : getCaseErrorMessage(error);
            showNotification({ type: 'error', message });
        } finally {
            setMdSaving(false);
        }
    }, [graph?.set.markdown_version, mdSaving, queryClient, setId, t]);

    const handleMdDiscard = () => {
        mdEditRef.current.reset();
        setMdDiscardOpen(false);
        setDrawerOpen(false);
        setSelectedNodeId('');
        requestRebuild(); // 画布按当前版本重建，丢掉本地改动
        if (setId) void deleteCaseMarkdownDraft(setId).catch(() => undefined);
    };

    // 进入 md 编辑态（或版本变化）时恢复本人服务端草稿：基于当前版本且非空才恢复，画布按 graph+ops 重建。
    useEffect(() => {
        if (!mdEditMode || !setId || !graph) return;
        const key = `${setId}:${graph.set.markdown_version}`;
        if (draftRestoredForRef.current === key) return;
        draftRestoredForRef.current = key;
        if (mdEditRef.current.count > 0) return;
        let cancelled = false;
        void fetchCaseMarkdownDraft(setId).then((draft) => {
            if (cancelled || !draft.exists || draft.base_version !== graph.set.markdown_version || draft.ops.length === 0) return;
            mdEditRef.current.load(draft.ops, tempKindsFromList(draft.temp_kinds));
            requestRebuild();
            showNotification({ type: 'information', message: t('caseManagement.markdown.draftRestored', { count: draft.ops.length }) });
        }).catch(() => undefined);
        return () => {
            cancelled = true;
        };
    }, [graph, mdEditMode, requestRebuild, setId, t]);

    // 草稿自动保存（防抖 2s）：有改动 PUT，清空后 DELETE；首次进入（从未有过改动）不发请求。
    useEffect(() => {
        if (!mdEditMode || !setId) return;
        if (draftTimerRef.current) window.clearTimeout(draftTimerRef.current);
        const count = mdEdit.count;
        if (count === 0 && draftPrevCountRef.current === 0) return;
        draftPrevCountRef.current = count;
        const base = graph?.set.markdown_version ?? 0;
        draftTimerRef.current = window.setTimeout(() => {
            const ctl = mdEditRef.current;
            if (ctl.count !== count) return;
            const req = count > 0
                ? putCaseMarkdownDraft(setId, { base_version: base, ops: ctl.getOps(), temp_kinds: tempKindsToList(ctl.tempKinds) })
                : deleteCaseMarkdownDraft(setId);
            void req.catch(() => undefined);
        }, 2000);
        return () => {
            if (draftTimerRef.current) window.clearTimeout(draftTimerRef.current);
        };
    }, [graph?.set.markdown_version, mdEdit.count, mdEditMode, setId]);

    // ===== md 集合：脑图 / 原文切换 =====

    const toggleMdDocView = () => {
        setMdDocView((open) => !open);
        setSelectedCase(null);
        setSelectedNodeId('');
        setDrawerOpen(false);
    };

    // ===== md 集合：全文编辑（整篇替换落新版本） =====

    const openRawEdit = async () => {
        if (!setId) return;
        if (mdEditRef.current.count > 0) {
            showNotification({ type: 'warning', message: t('caseManagement.markdown.rawEditBlocked') });
            return;
        }
        rawEditForm.resetFields();
        setRawEditOpen(true);
        setRawEditLoading(true);
        try {
            const content = await fetchCaseMarkdownContent(setId, 0);
            rawEditForm.setFieldsValue({ content: content.content });
            setRawEditBase(content.markdown_version);
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
            setRawEditOpen(false);
        } finally {
            setRawEditLoading(false);
        }
    };

    const handleRawEditSave = async ({ content }: { content: string }) => {
        if (!setId || rawEditSaving) return;
        setRawEditSaving(true);
        try {
            const result = await replaceCaseMarkdownContent(setId, { base_version: rawEditBase, content });
            showNotification({
                type: 'success',
                message: isPlain
                    ? t('caseManagement.markdown.plainSaveSuccess', { version: result.markdown_version })
                    : t('caseManagement.markdown.saveSuccess', { version: result.markdown_version, count: result.case_count }),
            });
            setRawEditOpen(false);
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph', setId] });
            void queryClient.invalidateQueries({ queryKey: caseQueryKeys.versions(setId) });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        } catch (error) {
            const code = getApiErrorCode(error);
            const message = code === 'CASE_MARKDOWN_VERSION_CONFLICT'
                ? t('caseManagement.markdown.saveConflict')
                : getCaseErrorMessage(error);
            // 正文本身的问题（解析不出用例 / 解析失败）报在文本框下方，同时提示
            if (code === 'CASE_MARKDOWN_NO_CASES' || code === 'CASE_MARKDOWN_PARSE_FAILED') {
                rawEditForm.setFields([{ name: 'content', errors: [message] }]);
            }
            showNotification({ type: 'error', message });
        } finally {
            setRawEditSaving(false);
        }
    };

    const handleRollback = async () => {
        if (!setId || rollbackPending) return;
        setRollbackPending(true);
        try {
            const result = await rollbackCaseMarkdown(setId, version);
            showNotification({ type: 'success', message: t('caseManagement.markdown.rollbackSuccess', { version: result.markdown_version }) });
            setRollbackOpen(false);
            setVersion(WORKING_COPY_VERSION);
            setSelectedCase(null);
            setSelectedNodeId('');
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph', setId] });
            void queryClient.invalidateQueries({ queryKey: caseQueryKeys.versions(setId) });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setRollbackPending(false);
        }
    };

    // ===== 保存（commit）与冲突 =====

    const handleCommit = useCallback(async () => {
        if (commitPending || !editMode) return;
        setCommitPending(true);
        try {
            const outcome = await draftRef.current.commitAll();
            if (outcome.status === 'empty') {
                showNotification({ type: 'information', message: t('caseManagement.draft.saveNoChanges') });
            } else if (outcome.status === 'unsaved') {
                showNotification({ type: 'warning', message: t('caseManagement.draft.saveBlocked') });
            } else if (outcome.status === 'conflict') {
                setCommitConflicts(outcome.conflicts);
            }
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setCommitPending(false);
        }
    }, [commitPending, editMode, t]);
    /** 保存入口：先弹改动汇总确认（照 qc-infra），确认后才整批落新版本 */
    const openMdSaveConfirm = useCallback(async () => {
        if (mdEditRef.current.count === 0) {
            showNotification({ type: 'information', message: t('caseManagement.markdown.saveNoChanges') });
            return;
        }
        setMdSaveConfirmOpen(true);
    }, [t]);
    const handleCommitRef = useRef(handleCommit);
    handleCommitRef.current = mdEditMode ? openMdSaveConfirm : handleCommit;

    useEffect(() => {
        if (!editMode && !mdEditMode) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && (event.key === 's' || event.key === 'S')) {
                event.preventDefault();
                void handleCommitRef.current();
            }
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [editMode, mdEditMode]);

    // 视图与编辑快捷键（照 qc-infra）：+/= 放大、- 缩小、0 复位、F 回到顶部；⌘Z/⌘⇧Z/Ctrl+Y 撤销重做；Esc 退全屏；
    // 捕获阶段先于 mind-elixir 自带键位处理（它的 Ctrl+Z 走不通本地 ops 队列）。
    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            const typing = isTextEntryElement(event.target);
            const mod = event.metaKey || event.ctrlKey;
            const api = handleUndoRef.current;
            if (event.key === 'Escape' && fullscreen && !typing) {
                setFullscreen(false);
                return;
            }
            // 看原文时画布不在页面上：缩放、撤销重做等画布快捷键都不响应，免得改到看不见的脑图
            if (showDocumentRef.current) return;
            if (!typing && !mod && !event.altKey) {
                if (event.key === '+' || event.key === '=' || event.key === '＋') {
                    event.preventDefault();
                    api.zoomStep(1);
                    return;
                }
                if (event.key === '-' || event.key === '－') {
                    event.preventDefault();
                    api.zoomStep(-1);
                    return;
                }
                if (event.key === 'f' || event.key === 'F') {
                    event.preventDefault();
                    api.backTop();
                    return;
                }
                if (event.key === '0') {
                    event.preventDefault();
                    api.reset();
                    return;
                }
            }
            if (!mdEditMode) return;
            if (!typing && mod && (event.key === 'z' || event.key === 'Z')) {
                event.preventDefault();
                event.stopPropagation();
                if (event.shiftKey) api.redo();
                else api.undo();
                return;
            }
            if (!typing && mod && (event.key === 'y' || event.key === 'Y')) {
                event.preventDefault();
                event.stopPropagation();
                api.redo();
                return;
            }
            if (!typing && event.key === 'Tab' && event.shiftKey && instanceRef.current?.currentNode) {
                event.preventDefault();
                event.stopPropagation();
                showNotification({ type: 'warning', message: t('caseManagement.markdown.blockLevelShift') });
            }
        };
        window.addEventListener('keydown', onKeyDown, true);
        return () => window.removeEventListener('keydown', onKeyDown, true);
    }, [fullscreen, mdEditMode, t]);

    // md 编辑态有未保存修改时拦一下刷新/关闭（本期无服务端草稿）
    useEffect(() => {
        if (!mdEditMode || mdEdit.count === 0) return;
        const onBeforeUnload = (event: BeforeUnloadEvent) => {
            event.preventDefault();
            event.returnValue = '';
        };
        window.addEventListener('beforeunload', onBeforeUnload);
        return () => window.removeEventListener('beforeunload', onBeforeUnload);
    }, [mdEdit.count, mdEditMode]);

    const handleRetryKeepMine = async () => {
        if (!setId || !commitConflicts) return;
        setCommitPending(true);
        try {
            const fresh = await fetchCaseSetGraph(setId, WORKING_COPY_VERSION);
            const versions: Record<string, number> = {};
            const mergeIds = new Set(commitConflicts.filter((item) => item.kind === 'MERGE').map((item) => item.case_id));
            for (const caseItem of fresh.cases ?? []) {
                if (mergeIds.has(caseItem.id)) versions[caseItem.id] = caseItem.case_version;
            }
            draftRef.current.dispatch({ type: 'rebase', versions });
            const outcome = await draftRef.current.commitAll();
            if (outcome.status === 'conflict') setCommitConflicts(outcome.conflicts);
            else if (outcome.status === 'unsaved') showNotification({ type: 'warning', message: t('caseManagement.draft.saveBlocked') });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setCommitPending(false);
        }
    };

    const handleDiscardConflictOp = (caseId: string) => {
        draftRef.current.dispatch({ type: 'discardOps', keys: [caseId] });
        setCommitConflicts((prev) => {
            const next = (prev ?? []).filter((item) => item.case_id !== caseId);
            return next.length > 0 ? next : null;
        });
        showNotification({ type: 'success', message: t('caseManagement.draft.discardedOp') });
        requestRebuild();
    };

    const handleResolveMerge = async (chooseMineKeys: string[]) => {
        setMergeResolving(true);
        try {
            await draft.resolveMerge(chooseMineKeys);
            showNotification({ type: 'success', message: t('caseManagement.draft.mergeMerged') });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setMergeResolving(false);
        }
    };

    const handleDiscardDraft = async () => {
        setDiscarding(true);
        try {
            await draft.discardAll();
            showNotification({ type: 'success', message: t('caseManagement.draft.discardSuccess') });
            setDiscardOpen(false);
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setDiscarding(false);
        }
    };

    /** 放弃单条草稿（TC_M06_003）：仅回退该用例的 ops 项，新建用例节点随重建移除。 */
    const handleDiscardOne = useCallback((selection: CaseEditSelection) => {
        draft.dispatch({ type: 'discardOps', keys: [selection.key] });
        showNotification({ type: 'success', message: t('caseManagement.draft.discardedOp') });
        requestRebuild();
    }, [draft, requestRebuild, t]);

    // ===== 发布 =====

    const lastPublishedSeq = graph?.set.last_published_commit_seq ?? 0;
    const changesQuery = useQuery({
        queryKey: ['case-set-changes', setId ?? '', lastPublishedSeq],
        queryFn: () => fetchCaseSetChanges(setId!, lastPublishedSeq),
        enabled: publishOpen && Boolean(setId) && Boolean(graph),
    });

    const handlePublish = async () => {
        if (!setId) return;
        try {
            const result = await publishMutation.mutateAsync({ id: setId });
            showNotification({ type: 'success', message: t('caseManagement.mindmap.publishSuccess', { version: result.version }) });
            setPublishOpen(false);
        } catch (error) {
            if (isPublishNoChangesError(error)) {
                showNotification({ type: 'information', message: t('caseManagement.mindmap.publishNoChanges') });
                setPublishOpen(false);
                return;
            }
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        }
    };

    // ===== 派生展示 =====

    const versionOptions = useMemo(() => {
        if (isMarkdown) {
            // md 集合：没有工作副本，版本列表即推送历史（新→旧）
            return (versionsQuery.data ?? []).map((item) => ({
                value: String(item.version),
                // 纯文档没有用例，版本项不写条数
                label: t(isPlain ? 'caseManagement.markdown.plainVersionOption' : 'caseManagement.markdown.versionOption', {
                    version: item.version,
                    count: item.case_count ?? 0,
                    source: t(`caseManagement.markdown.source${item.source === 'edit' ? 'Edit' : item.source === 'rollback' ? 'Rollback' : 'Import'}`),
                }),
            }));
        }
        const published = (versionsQuery.data ?? []).map((item) => ({
            value: String(item.version),
            label: t('caseManagement.mindmap.versionLabel', { version: item.version }),
        }));
        return [{ value: String(WORKING_COPY_VERSION), label: t('caseManagement.mindmap.workingCopy') }, ...published];
    }, [isMarkdown, isPlain, t, versionsQuery.data]);

    const unsavedCount = editMode ? countDraftChanges(draft.state) : 0;
    const unpublishedCount = graph ? Math.max(graph.set.commit_seq + extraCommits - graph.set.last_published_commit_seq, 0) : 0;
    /** 集合内草稿态用例数（发布默认排除，发布弹窗提示用，TC_M06_018）。 */
    const draftCaseCount = useMemo(
        () => (graph?.cases ?? []).filter((caseItem) => caseItem.lifecycle === 'DRAFT').length,
        [graph],
    );
    /** 空集合（无用例且无本地草稿改动）→ 画布起步卡片（TC_M05_004）。 */
    const showEmptyStarter = editMode && Boolean(graph) && (graph?.cases ?? []).length === 0 && unsavedCount === 0;
    const reviewTag = headerReviewStatus ? getReviewStatusTag(headerReviewStatus) : null;
    const saveStatusText = (() => {
        switch (draft.saveStatus) {
            case 'saving':
                return t('caseManagement.draft.autosaveSaving');
            case 'saved':
                return t('caseManagement.draft.autosaveSaved');
            case 'error':
                return t('caseManagement.draft.autosaveError');
            case 'conflict':
                return t('caseManagement.draft.autosaveConflict');
            default:
                return '';
        }
    })();

    const selectedNodeClass = editMode && selectedNodeId ? classifyDraftNode(selectedNodeId, draft.state) : null;
    const selectedIsTempCase = selectedNodeClass?.kind === 'case' && selectedNodeClass.isTemp;
    const selectedExistingCaseId = selectedNodeClass?.kind === 'case' && !selectedNodeClass.isTemp ? selectedNodeClass.caseId : undefined;

    const caseId = !editMode && !mdEditMode ? selectedCase?.id : drawerOpen ? selectedExistingCaseId : undefined;
    const reviewId = drawerOpen && drawerTab === 'review' ? openReviewQuery.data?.head.id : undefined;
    usePublishPageSnapshot({
        selection: caseId || reviewId ? { caseId, reviewId } : undefined,
        read: reviewId ? undefined : { tool: 'codrive.case_set.get', args: { set_id: setId,
            ...(isMarkdown ? { format: 'markdown', version: isWorkingCopy ? undefined : version } :
                isWorkingCopy ? { view: 'working' } : { view: 'published', version }) } },
    });
    const openDrawerTab = (tab: DrawerTab) => {
        setDrawerTab(tab);
        setDrawerOpen(true);
        // md 集合打开评审：脑图切到「用例」档（默认「二级」只显示分组，用例节点收着，没法逐条点着标）；
        // 已是「用例」「全部」档不动
        if (tab === 'review' && mdEditMode && activeLevel !== 'case' && activeLevel !== 'all') {
            handleLevel('case', mdSelection ? (mdSelection.isTemp ? mdSelection.key : caseNodeId(mdSelection.key)) : undefined);
        }
    };

    /** md 评审 tab 点状态档：在筛选条的「状态」里加上 / 去掉这一档 */
    const toggleStatusFilter = (value: string) => {
        const status = new Set(filters.status);
        if (status.has(value)) status.delete(value);
        else status.add(value);
        setFilters({ ...filters, status });
    };

    /** 既有分组删除确认：调接口，成功后刷新脑图与列表计数（连同删除时一并刷新回收站与评审）。 */
    const confirmGroupDelete = async (mode: CaseGroupDeleteMode) => {
        const target = groupDelete;
        if (!target || groupDeleting) return;
        setGroupDeleting(true);
        try {
            const result = await deleteCaseGroup(target.groupId, mode);
            let message: string;
            if (target.check.subtree_group_count === 0 && target.check.subtree_case_count === 0) {
                message = t('caseManagement.groupDelete.successEmpty', { name: target.name });
            } else if (result.mode === 'RECYCLE') {
                message = t('caseManagement.groupDelete.successRecycle', { name: target.name, cases: result.deleted_case_ids.length });
            } else {
                message = t('caseManagement.groupDelete.successLift', {
                    name: target.name, groups: result.moved_group_ids.length, cases: result.moved_case_ids.length, target: target.targetName,
                });
            }
            showNotification({ type: 'success', message });
            setGroupDelete(null);
            refreshGraph();
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
            if (result.mode === 'RECYCLE') {
                void queryClient.invalidateQueries({ queryKey: ['case-recycle'] });
                void queryClient.invalidateQueries({ queryKey: caseQueryKeys.reviews(setId) });
                void queryClient.invalidateQueries({ queryKey: ['case-review'] });
            }
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setGroupDeleting(false);
        }
    };

    const canvasReady = model && (!editMode || draft.ready);

    return (
        <div className={`flex min-h-0 min-w-0 flex-1 flex-col bg-[var(--color-bg-secondary,var(--app-surface-alt))] ${fullscreen ? 'fixed inset-0 z-[60]' : ''}`}>
            <div className="flex shrink-0 flex-wrap items-center gap-3 bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-3">
                <Link
                    to={backToListPath}
                    aria-label={t('caseManagement.mindmap.backToList')}
                    className="flex size-[28px] shrink-0 items-center justify-center rounded-full text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                >
                    <ArrowLeft size={16} />
                </Link>
                <span className="max-w-[32vw] truncate text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]" title={graph?.set?.name}>
                    {graph?.set?.name ?? ''}
                </span>
                {reviewTag && headerReviewStatus && (!isMarkdown || mdEditable) ? (
                    <Tag variant={reviewTag.variant} tone={reviewTag.tone}>
                        {getReviewStatusLabel(headerReviewStatus)}
                    </Tag>
                ) : null}
                {graph ? (
                    <span className="text-[12px] tabular-nums text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        {isMarkdown
                            ? t('caseManagement.markdown.versionBadge', { version: graph.set.markdown_version })
                            : t('caseManagement.list.headVersion', { version: graph.set.head_version })}
                    </span>
                ) : null}
                {graph?.set.blocking_op ? (
                    <Tag variant="status" tone="warning">{getBlockingOpLabel(graph.set.blocking_op)}</Tag>
                ) : null}
                {editMode ? (
                    <span className="inline-flex items-center gap-2 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        <span className={unsavedCount > 0 ? 'text-[var(--color-function-warning,#f79009)]' : ''}>
                            {t('caseManagement.draft.statusUnsaved', { count: unsavedCount })}
                        </span>
                        <span aria-hidden>·</span>
                        <span className={unpublishedCount > 0 ? 'text-[var(--color-function-warning,#f79009)]' : ''}>
                            {t('caseManagement.draft.statusUnpublished', { count: unpublishedCount })}
                        </span>
                        {saveStatusText ? (
                            <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{saveStatusText}</span>
                        ) : null}
                    </span>
                ) : null}
                {mdEditMode ? (
                    <span className={`text-[12px] tabular-nums ${mdEdit.count > 0 ? 'text-[var(--color-function-warning,#f79009)]' : 'text-[var(--color-text-text-secondary,var(--app-text-secondary))]'}`}>
                        {t('caseManagement.markdown.unsaved', { count: mdEdit.count })}
                    </span>
                ) : null}
                <div className="ml-auto flex flex-wrap items-center gap-2">
                    {editMode ? (
                        <>
                            <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => addCaseNode()}>
                                <span className="inline-flex items-center gap-1"><Plus size={12} aria-hidden />{t('caseManagement.mindmapEdit.addCase')}</span>
                            </Button>
                            <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => addGroupNode()}>
                                <span className="inline-flex items-center gap-1"><FolderPlus size={12} aria-hidden />{t('caseManagement.mindmapEdit.addGroup')}</span>
                            </Button>
                            <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => openDrawerTab('review')}>
                                <span className="inline-flex items-center gap-1"><ListChecks size={12} aria-hidden />{t('caseManagement.mindmapEdit.tabReview')}</span>
                            </Button>
                            {unsavedCount > 0 ? (
                                <Button type="secondary" size="xs" h={28} px={10} radius={99} disabled={discarding} onClick={() => setDiscardOpen(true)}>
                                    <span className="inline-flex items-center gap-1"><Trash2 size={12} aria-hidden />{t('caseManagement.draft.discard')}</span>
                                </Button>
                            ) : null}
                            <Tooltip label={t('caseManagement.draft.saveShortcut')}>
                                <span className="inline-flex">
                                    <Button
                                        type="primary"
                                        size="xs"
                                        h={28}
                                        px={12}
                                        radius={99}
                                        loading={commitPending}
                                        disabled={unsavedCount === 0}
                                        onClick={() => void handleCommit()}
                                    >
                                        {t('caseManagement.draft.save')}
                                    </Button>
                                </span>
                            </Tooltip>
                        </>
                    ) : null}
                    {mdEditMode ? (
                        <>
                            {/* 看原文时脑图不在页面上，只留「编辑原文」 */}
                            {!mdDocView ? (
                                <>
                                    <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => addCaseNode()}>
                                        <span className="inline-flex items-center gap-1"><Plus size={12} aria-hidden />{t('caseManagement.mindmapEdit.addCase')}</span>
                                    </Button>
                                    <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => addGroupNode()}>
                                        <span className="inline-flex items-center gap-1"><FolderPlus size={12} aria-hidden />{t('caseManagement.mindmapEdit.addGroup')}</span>
                                    </Button>
                                    <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => openDrawerTab('review')}>
                                        <span className="inline-flex items-center gap-1"><ListChecks size={12} aria-hidden />{t('caseManagement.mindmapEdit.tabReview')}</span>
                                    </Button>
                                </>
                            ) : null}
                            <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => void openRawEdit()}>
                                <span className="inline-flex items-center gap-1"><FileText size={12} aria-hidden />{t('caseManagement.markdown.rawEdit')}</span>
                            </Button>
                            {mdEdit.count > 0 ? (
                                <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => setMdDiscardOpen(true)}>
                                    <span className="inline-flex items-center gap-1"><Trash2 size={12} aria-hidden />{t('caseManagement.markdown.discard')}</span>
                                </Button>
                            ) : null}
                            {!mdDocView ? (
                                <Tooltip label={t('caseManagement.draft.saveShortcut')}>
                                    <span className="inline-flex">
                                        <Button
                                            type="primary"
                                            size="xs"
                                            h={28}
                                            px={12}
                                            radius={99}
                                            loading={mdSaving}
                                            disabled={mdEdit.count === 0}
                                            onClick={() => void openMdSaveConfirm()}
                                        >
                                            {t('caseManagement.markdown.save')}
                                        </Button>
                                    </span>
                                </Tooltip>
                            ) : null}
                        </>
                    ) : null}
                    {/* 有未保存的脑图修改时不让切走：脑图切回来会按图谱重建画布 */}
                    {isMarkdown && !isPlain ? (
                        <Tooltip label={t('caseManagement.markdown.docViewBlocked')} disabled={mdDocView || mdEdit.count === 0}>
                            <span className="inline-flex">
                                <Button
                                    type="secondary"
                                    size="xs"
                                    h={28}
                                    px={10}
                                    radius={99}
                                    disabled={!mdDocView && mdEdit.count > 0}
                                    onClick={toggleMdDocView}
                                >
                                    <span className="inline-flex items-center gap-1">
                                        {mdDocView ? <IconSitemap size={12} aria-hidden /> : <IconFileText size={12} aria-hidden />}
                                        {t(mdDocView ? 'caseManagement.markdown.viewMindmap' : 'caseManagement.markdown.viewDocument')}
                                    </span>
                                </Button>
                            </span>
                        </Tooltip>
                    ) : null}
                    {isPlain && isWorkingCopy && !graph?.set.blocking_op ? (
                        <Button type="secondary" size="xs" h={28} px={10} radius={99} onClick={() => void openRawEdit()}>
                            <span className="inline-flex items-center gap-1"><FileText size={12} aria-hidden />{t('caseManagement.markdown.rawEdit')}</span>
                        </Button>
                    ) : null}
                    {/* 看原文（含纯文档）时没有节点，不出搜索和定位 */}
                    {!showDocument ? (
                        <>
                            {/* 节点搜索（TC_M05_008）：输入定位首个匹配，Enter 轮转后续匹配 */}
                            <span className="inline-flex items-center gap-1.5">
                                <SearchInput
                                    size="xs"
                                    h={28}
                                    styles={{ container: { borderRadius: 99 }, input: { borderRadius: 99 } }}
                                    value={nodeSearch}
                                    onChange={(event) => setNodeSearch(event.target.value)}
                                    onClear={() => setNodeSearch('')}
                                    onKeyDown={(event) => {
                                        if (event.key === 'Enter') handleSearchEnter();
                                    }}
                                    placeholder={t('caseManagement.mindmap.searchPlaceholder')}
                                    className="w-[160px]"
                                />
                                {debouncedNodeSearch ? (
                                    <span className="whitespace-nowrap text-[12px] tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                        {t('caseManagement.mindmap.searchMatches', { count: searchHits.length })}
                                    </span>
                                ) : null}
                            </span>
                            {/* 定位选中节点（TC_M05_007） */}
                            <Tooltip label={t('caseManagement.mindmap.locateSelected')}>
                            <button
                                type="button"
                                aria-label={t('caseManagement.mindmap.locateSelected')}
                                className="flex size-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                                onClick={handleLocateSelected}
                            >
                                <Crosshair size={14} aria-hidden />
                            </button>
                            </Tooltip>
                        </>
                    ) : null}
                    {/* 「新建」出来的普通集合也能下载：后端按当前查看的版本现生成（0 工作副本，>0 已发布版本） */}
                    {graph ? (
                        <Tooltip label={t('caseManagement.markdown.downloadMd')}>
                        <a
                            // 用集合 id 不用 doc_key：doc_key 常带中文，测试环境经网关后按 doc_key 查不到集合
                            href={caseMarkdownDownloadUrl(graph.set.id, version)}
                            download
                            aria-label={t('caseManagement.markdown.downloadMd')}
                            className="flex size-[28px] shrink-0 items-center justify-center rounded-full text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                        >
                            <Download size={14} aria-hidden />
                        </a>
                        </Tooltip>
                    ) : null}
                    {/* md 集合只有两种 tradeui 方言能导 XMind；普通集合按模块树现生成 */}
                    {graph && (!isMarkdown || mdEditable) ? (
                        <Tooltip label={t('caseManagement.markdown.downloadXmind')}>
                        <a
                            href={caseMarkdownXMindUrl(graph.set.id, version)}
                            download
                            aria-label={t('caseManagement.markdown.downloadXmind')}
                            className="flex size-[28px] shrink-0 items-center justify-center rounded-full text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                        >
                            <FileDown size={14} aria-hidden />
                        </a>
                        </Tooltip>
                    ) : null}
                    <Select
                        data={versionOptions}
                        value={String(isMarkdown && version === WORKING_COPY_VERSION ? (graph?.set.markdown_version ?? 0) : version)}
                        onChange={(value: string | null) => {
                            const next = value ? Number(value) : WORKING_COPY_VERSION;
                            // md 集合：选回最新版本即 version=0（接口按最新读），推送出新版本后不会钉在旧版本号上；
                            // 切版本即放弃未保存的脑图修改（本期无服务端草稿）
                            if (isMarkdown) mdEditRef.current.reset();
                            setVersion(isMarkdown && next === graph?.set.markdown_version ? WORKING_COPY_VERSION : next);
                            setSelectedCase(null);
                            setSelectedNodeId('');
                            setDrawerOpen(false);
                        }}
                        placeholder={t('caseManagement.mindmap.versionPlaceholder')}
                        allowDeselect={false}
                        size="xs"
                        className="w-[140px]"
                    />
                    {isWorkingCopy && !isMarkdown ? (
                        <Tooltip label={t('caseManagement.mindmap.publishNoChanges')} disabled={unpublishedCount !== 0}>
                            <span className="inline-flex">
                                <Button
                                    type="primary"
                                    size="xs"
                                    h={28}
                                    px={12}
                                    radius={99}
                                    // 无未发布变更时禁用，避免误导的「将发布 N 处」弹窗（TC_M06_019）
                                    disabled={Boolean(graph?.set.blocking_op) || unpublishedCount === 0}
                                    onClick={() => setPublishOpen(true)}
                                >
                                    {t('caseManagement.mindmap.publish')}
                                </Button>
                            </span>
                        </Tooltip>
                    ) : null}
                </div>
            </div>
            {!isWorkingCopy ? (
                <div className="flex shrink-0 items-center gap-3 bg-[var(--color-bg-tertiary,rgba(0,0,0,0.04))] px-4 py-1.5 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    <span>{t('caseManagement.mindmap.viewingVersion', { version })}</span>
                    {isMarkdown ? (
                        <Button type="secondary" size="xs" h={24} px={10} radius={99} onClick={() => setRollbackOpen(true)}>
                            <span className="inline-flex items-center gap-1"><RotateCcw size={12} aria-hidden />{t('caseManagement.markdown.rollback', { version })}</span>
                        </Button>
                    ) : null}
                </div>
            ) : null}
            {model && !showDocument ? (
                <CaseMindViewBar
                    levels={levels}
                    currentLevel={activeLevel}
                    onLevel={handleLevel}
                    onBackTop={handleBackTop}
                    zoomPercent={zoomPercent}
                    onZoomIn={() => zoomStep(1)}
                    onZoomOut={() => zoomStep(-1)}
                    onZoomReset={handleZoomReset}
                    fullscreen={fullscreen}
                    onToggleFullscreen={() => setFullscreen((open) => !open)}
                    editing={mdEditMode}
                    canUndo={mdEdit.canUndo}
                    canRedo={mdEdit.canRedo}
                    onUndo={handleUndo}
                    onRedo={handleRedo}
                />
            ) : null}
            {isMarkdown && mdSource && !showDocument ? (
                <CaseMindFilterBar options={filterOptions} groups={mdSource.groups ?? []} filters={filters} onChange={setFilters} />
            ) : null}
            {visibleCaseIds && visibleCaseIds.size === 0 && !showDocument ? (
                <div className="shrink-0 bg-[var(--color-bg-tertiary,rgba(0,0,0,0.04))] px-4 py-1.5 text-[12px] text-[var(--color-function-warning,#f79009)]">
                    {t('caseManagement.mindmap.filterEmpty')}
                </div>
            ) : null}
            {isMarkdown && isWorkingCopy ? (
                <div className="shrink-0 bg-[var(--color-bg-tertiary,rgba(0,0,0,0.04))] px-4 py-1.5 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t(isPlain
                        ? 'caseManagement.markdown.plainHint'
                        : mdDocView
                            ? 'caseManagement.markdown.docViewHint'
                            : mdEditable ? 'caseManagement.markdown.readOnlyHint' : 'caseManagement.markdown.readOnlyUnsupported')}
                </div>
            ) : null}
            {isWorkingCopy && graph?.set.blocking_op ? (
                <div className="shrink-0 bg-[var(--color-bg-tertiary,rgba(0,0,0,0.04))] px-4 py-1.5 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.mindmapEdit.readOnlyBlocking', { op: getBlockingOpLabel(graph.set.blocking_op) })}
                </div>
            ) : null}
            <div className="relative min-h-0 flex-1">
                {graphQuery.isLoading ? (
                    <SectionLoading height="100%" />
                ) : graphQuery.isError ? (
                    <div className="flex h-full items-center justify-center">
                        <EmptyState label={getCaseErrorMessage(graphQuery.error)} />
                    </div>
                ) : showDocument ? (
                    docContentQuery.isLoading ? (
                        <SectionLoading height="100%" />
                    ) : docContentQuery.isError ? (
                        <div className="flex h-full items-center justify-center">
                            <EmptyState label={getCaseErrorMessage(docContentQuery.error)} />
                        </div>
                    ) : (
                        <ArtifactPreviewBody
                            fileName="content.md"
                            body={docContentQuery.data?.content ?? ''}
                            scrollClassName="h-full overflow-auto bg-[var(--color-bg-primary,var(--app-surface))] px-6 py-4"
                            plainPreClassName="m-0 whitespace-pre-wrap break-words font-mono text-[13px] leading-7 text-[var(--color-text-text-primary,var(--app-text))]"
                        />
                    )
                ) : canvasReady ? (
                    <CaseMindmapCanvas model={model} readOnly={!editMode && !mdEditMode} hooksRef={hooksRef} instanceRef={instanceRef} />
                ) : model ? (
                    <SectionLoading height="100%" />
                ) : null}
                {/* 空集合起步卡片（TC_M05_004）：只保留「粘贴导入」。「从基线复制」功能未做；「MCP 接入指引」原一行命令指向的是 Cursor 任务适配器而非 Codrive Agent MCP、且对已有集合是走变更提案，2026-11-18 按用户要求一并去掉，待接入链路验证后再加回 */}
                {showEmptyStarter && canvasReady ? (
                    <div className="pointer-events-none absolute inset-0 z-[5] flex items-center justify-end pr-10">
                        <div className="pointer-events-auto flex w-[360px] max-w-[calc(100vw-48px)] flex-col gap-3 rounded-[14px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-5 shadow-[0_8px_24px_rgba(0,0,0,0.08)]">
                            <div className="text-[15px] font-semibold text-[var(--color-text-text-primary,var(--app-text))]">
                                {t('caseManagement.mindmap.emptyTitle')}
                            </div>
                            <div className="flex flex-col gap-2">
                                <Button type="primary" h={32} px={14} radius={99} onClick={() => setEmptyImportOpen(true)}>
                                    <span className="inline-flex items-center gap-1.5"><ClipboardPaste size={14} aria-hidden />{t('caseManagement.mindmap.emptyPasteImport')}</span>
                                </Button>
                            </div>
                        </div>
                    </div>
                ) : null}
            </div>

            {/* 只读态详情抽屉（历史版本 / blocking） */}
            {!editMode && !mdEditMode ? <CaseDetailDrawer caseItem={selectedCase} onClose={() => setSelectedCase(null)} showNo={!isMarkdown} /> : null}

            {/* md 编辑态右侧抽屉：标题 + 原文（§21.5） */}
            {mdEditMode ? (
                <RightDrawer
                    open={drawerOpen}
                    onOpenChange={(open) => {
                        if (!open) setDrawerOpen(false);
                    }}
                    width="min(520px, calc(100vw - 48px))"
                    withOverlay={false}
                    closeOnClickOutside={false}
                    removeScrollLock
                >
                    <div className="flex h-full min-h-0 flex-col bg-[var(--color-bg-primary,var(--app-surface))]">
                        <div className="flex shrink-0 items-center gap-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-4 py-2.5">
                            {(['edit', 'review'] as DrawerTab[]).map((tab) => (
                                <button
                                    key={tab}
                                    type="button"
                                    className={`cursor-pointer rounded-full border-0 px-3 py-1 text-[13px] ${drawerTab === tab
                                        ? 'bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))] font-medium text-[var(--color-text-text-primary,var(--app-text))]'
                                        : 'bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]'}`}
                                    onClick={() => openDrawerTab(tab)}
                                >
                                    {t(`caseManagement.mindmapEdit.tab${tab === 'edit' ? 'Edit' : 'Review'}`)}
                                </button>
                            ))}
                            <button
                                type="button"
                                aria-label={t('caseManagement.common.close')}
                                className="ml-auto flex size-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))]"
                                onClick={() => setDrawerOpen(false)}
                            >
                                <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
                                    <path d="M3 3l10 10M13 3L3 13" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                                </svg>
                            </button>
                        </div>
                        {drawerTab === 'review' && setId && graph ? (
                            <CaseMarkdownReviewPanel
                                setId={setId}
                                active={drawerOpen && drawerTab === 'review'}
                                markdownVersion={graph.set.markdown_version ?? 0}
                                reviewStatus={graph.set.effective_review_status}
                                statusOptions={filterOptions.status}
                                selectedStatus={filters.status}
                                onToggleStatus={toggleStatusFilter}
                                unsavedCount={mdEdit.count}
                                currentCase={mdReviewCase}
                                onSetStatus={(name) => {
                                    if (mdSelection) mdSetStatus(mdSelection.key, name);
                                }}
                            />
                        ) : (
                            <CaseMarkdownEditPanel selection={mdSelection} onApply={handleMdApply} />
                        )}
                    </div>
                </RightDrawer>
            ) : null}

            {/* 编辑态右侧抽屉：编辑 / 评审 / 提案 */}
            {editMode && setId ? (
                <RightDrawer
                    open={drawerOpen}
                    onOpenChange={(open) => {
                        if (!open) setDrawerOpen(false);
                    }}
                    width="min(520px, calc(100vw - 48px))"
                    withOverlay={false}
                    closeOnClickOutside={false}
                    removeScrollLock
                >
                    <div className="flex h-full min-h-0 flex-col bg-[var(--color-bg-primary,var(--app-surface))]">
                        <div className="flex shrink-0 items-center gap-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-4 py-2.5">
                            {(['edit', 'review'] as DrawerTab[]).map((tab) => (
                                <button
                                    key={tab}
                                    type="button"
                                    className={`cursor-pointer rounded-full border-0 px-3 py-1 text-[13px] ${drawerTab === tab
                                        ? 'bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))] font-medium text-[var(--color-text-text-primary,var(--app-text))]'
                                        : 'bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]'}`}
                                    onClick={() => setDrawerTab(tab)}
                                >
                                    {t(`caseManagement.mindmapEdit.tab${tab === 'edit' ? 'Edit' : 'Review'}`)}
                                </button>
                            ))}
                            <button
                                type="button"
                                aria-label={t('caseManagement.common.close')}
                                className="ml-auto flex size-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))]"
                                onClick={() => setDrawerOpen(false)}
                            >
                                <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
                                    <path d="M3 3l10 10M13 3L3 13" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                                </svg>
                            </button>
                        </div>
                        {drawerTab === 'edit' ? (
                            <CaseEditPanel
                                selection={editSelection}
                                fieldDefs={fieldDefsQuery.data ?? []}
                                tagOptions={tagsQuery.data ?? []}
                                onChange={handleEditChange}
                                hasDraftOp={editSelection ? Boolean(draft.state.ops[editSelection.key]) : false}
                                onDiscardDraft={handleDiscardOne}
                            />
                        ) : null}
                        {drawerTab === 'review' ? (
                            <CaseReviewPanel
                                setId={setId}
                                active={drawerOpen && drawerTab === 'review'}
                                casesById={casesById}
                                selectedCaseId={selectedExistingCaseId}
                                selectedIsTemp={selectedIsTempCase}
                                onReviewSettled={refreshGraph}
                                onLocateCase={(caseId) => locateNode(caseNodeId(caseId))}
                            />
                        ) : null}
                    </div>
                </RightDrawer>
            ) : null}

            {/* 既有分组删除确认（立即生效） */}
            <CaseGroupDeleteDialog
                target={groupDelete}
                submitting={groupDeleting}
                onCancel={() => setGroupDelete(null)}
                onConfirm={(mode) => void confirmGroupDelete(mode)}
            />

            {/* commit 三方冲突 */}
            <CaseCommitConflictDialog
                conflicts={commitConflicts}
                casesById={casesById}
                draftOps={draft.state.ops}
                retrying={commitPending}
                onRetryKeepMine={() => void handleRetryKeepMine()}
                onDiscardOp={handleDiscardConflictOp}
                onClose={() => setCommitConflicts(null)}
            />

            {/* 本人多会话草稿合并冲突 */}
            <CaseDraftMergeDialog
                dialog={draft.mergeDialog}
                casesById={casesById}
                resolving={mergeResolving}
                onResolve={(keys) => void handleResolveMerge(keys)}
                onCancel={draft.dismissMergeDialog}
            />

            {/* 丢弃草稿确认：不可逆操作统一用 DangerConfirmDialog（与删除集合 / 模块同款红色确认） */}
            <DangerConfirmDialog
                open={discardOpen}
                onOpenChange={(open) => {
                    if (!open && !discarding) setDiscardOpen(false);
                }}
                title={t('caseManagement.draft.discardTitle')}
                description={t('caseManagement.draft.discardDescription', { count: unsavedCount })}
                confirmText={t('caseManagement.draft.discard')}
                cancelText={t('caseManagement.common.cancel')}
                loading={discarding}
                onConfirm={() => void handleDiscardDraft()}
            />

            <CaseMindContextMenu state={ctxMenu} onClose={() => setCtxMenu(null)} />

            {/* md 编辑态：保存前改动汇总确认 */}
            <Modal
                opened={mdSaveConfirmOpen}
                title={t('caseManagement.markdown.saveConfirmTitle')}
                onClose={() => setMdSaveConfirmOpen(false)}
                closeOnClickOutside={!mdSaving}
                closeOnEscape={!mdSaving}
                type="sm"
            >
                <div className="flex max-h-[50vh] flex-col gap-3 overflow-y-auto px-1 py-2 text-[13px]">
                    <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.markdown.saveConfirmHint')}</div>
                    {mdSaveSummary.map((row) => (
                        <div key={row.key} className="flex flex-col gap-1">
                            <div className="font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                                {t(`caseManagement.markdown.${row.key}`)}（{row.items.length}）
                            </div>
                            <ul className="m-0 flex list-disc flex-col gap-0.5 pl-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {row.items.map((item, index) => <li key={`${row.key}-${index}`} className="break-all">{item}</li>)}
                            </ul>
                        </div>
                    ))}
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" h={32} px={16} radius={99} disabled={mdSaving} onClick={() => setMdSaveConfirmOpen(false)}>
                            {t('caseManagement.common.cancel')}
                        </Button>
                        <Button
                            type="primary"
                            h={32}
                            px={16}
                            radius={99}
                            loading={mdSaving}
                            onClick={() => {
                                setMdSaveConfirmOpen(false);
                                void handleMdSave();
                            }}
                        >
                            {t('caseManagement.markdown.confirmSave')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>

            {/* md 编辑态：放弃未保存修改（不可逆，红色确认） */}
            <DangerConfirmDialog
                open={mdDiscardOpen}
                onOpenChange={(open) => {
                    if (!open) setMdDiscardOpen(false);
                }}
                title={t('caseManagement.markdown.discardTitle')}
                description={t('caseManagement.markdown.discardDescription', { count: mdEdit.count })}
                confirmText={t('caseManagement.markdown.discard')}
                cancelText={t('caseManagement.common.cancel')}
                onConfirm={handleMdDiscard}
            />

            {/* md 集合：全文编辑 */}
            <Form
                form={rawEditForm}
                name="caseMarkdownRawEdit"
                component={false}
                layout="vertical"
                requiredMark={false}
                onFinish={(values) => void handleRawEditSave(values)}
                onFinishFailed={(errorInfo) => scrollToFirstFormError(rawEditForm, errorInfo)}
            >
            <Modal
                opened={rawEditOpen}
                title={t('caseManagement.markdown.rawEditTitle')}
                onClose={() => setRawEditOpen(false)}
                closeOnClickOutside={!rawEditSaving}
                closeOnEscape={!rawEditSaving}
                type="lg"
            >
                <div className="flex flex-col gap-2 px-1 py-2">
                    <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        {t(isPlain ? 'caseManagement.markdown.plainRawEditHint' : 'caseManagement.markdown.rawEditHint', { version: rawEditBase })}
                    </div>
                    {rawEditLoading ? (
                        <SectionLoading height={240} />
                    ) : (
                        <FeedbackFormItem
                            name="content"
                            rules={[{ required: true, whitespace: true, message: t('caseManagement.markdown.rawEditEmpty') }]}
                            className="!mb-0"
                        >
                            <Textarea rows={24} className="w-full font-mono text-[12px]" />
                        </FeedbackFormItem>
                    )}
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" h={32} px={16} radius={99} disabled={rawEditSaving} onClick={() => setRawEditOpen(false)}>
                            {t('caseManagement.common.cancel')}
                        </Button>
                        <Button type="primary" h={32} px={16} radius={99} loading={rawEditSaving} disabled={rawEditLoading} onClick={() => rawEditForm.submit()}>
                            {t('caseManagement.markdown.save')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
            </Form>

            {/* md 集合：回滚到正在查看的历史版本（会生成新版本覆盖当前内容，红色确认） */}
            <DangerConfirmDialog
                open={rollbackOpen}
                onOpenChange={(open) => {
                    if (!open && !rollbackPending) setRollbackOpen(false);
                }}
                title={t('caseManagement.markdown.rollbackTitle')}
                description={t('caseManagement.markdown.rollbackDescription', { version })}
                confirmText={t('caseManagement.markdown.rollback', { version })}
                cancelText={t('caseManagement.common.cancel')}
                loading={rollbackPending}
                onConfirm={() => void handleRollback()}
            />

            {/* 发布确认（带未发布变更摘要） */}
            <Modal
                opened={publishOpen}
                title={t('caseManagement.mindmap.publishTitle')}
                onClose={() => setPublishOpen(false)}
                closeOnClickOutside={!publishMutation.isPending}
                closeOnEscape={!publishMutation.isPending}
                type="sm"
            >
                <div className="flex max-h-[56vh] flex-col gap-3 overflow-y-auto px-1 py-2">
                    <div className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        {t('caseManagement.mindmap.publishDescription', { count: Math.max(unpublishedCount, 1) })}
                    </div>
                    {draftCaseCount > 0 ? (
                        <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            {t('caseManagement.mindmap.publishDraftCasesExcluded', { count: draftCaseCount })}
                        </div>
                    ) : null}
                    {unsavedCount > 0 ? (
                        <div className="text-[12px] text-[var(--color-function-warning,#f79009)]">
                            {t('caseManagement.draft.publishDraftHint', { count: unsavedCount })}
                        </div>
                    ) : null}
                    <div className="flex flex-col gap-1">
                        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                            {t('caseManagement.draft.publishSummaryTitle')}
                        </div>
                        {changesQuery.isLoading ? (
                            <SectionLoading height={64} />
                        ) : (changesQuery.data?.commits ?? []).length === 0 ? (
                            <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {t('caseManagement.draft.publishChangesEmpty')}
                            </span>
                        ) : (
                            <div className="flex flex-col gap-0.5 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-1">
                                {(changesQuery.data?.commits ?? []).map((commit) => (
                                    <div key={commit.commit_seq} className="flex items-center gap-2 px-2 py-1 text-[12px]">
                                        <span className="tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">#{commit.commit_seq}</span>
                                        <Tag variant="category" tone="slate">{getCommitSourceLabel(commit.source)}</Tag>
                                        {commit.actor ? (
                                            <span className="truncate text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{commit.actor}</span>
                                        ) : null}
                                        <span className="text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                            {t('caseManagement.draft.publishTouched', { count: commit.touched_count })}
                                        </span>
                                        <span className="ml-auto tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                            {formatCaseDateTime(commit.created_at)}
                                        </span>
                                    </div>
                                ))}
                                {changesQuery.data?.has_more ? (
                                    <div className="px-2 py-1 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">…</div>
                                ) : null}
                            </div>
                        )}
                    </div>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" h={32} px={16} radius={99} onClick={() => setPublishOpen(false)}>
                            {t('caseManagement.common.cancel')}
                        </Button>
                        <Button type="primary" h={32} px={16} radius={99} loading={publishMutation.isPending} onClick={() => void handlePublish()}>
                            {t('caseManagement.mindmap.publish')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>

            {/* 空集合起步卡片的「粘贴导入」：预选当前集合为导入目标 */}
            {graph ? (
                <CaseImportWizard
                    open={emptyImportOpen}
                    onClose={() => {
                        setEmptyImportOpen(false);
                        refreshGraph();
                    }}
                    spaceId={graph.set.space_id}
                    businessId={graph.set.business_id}
                    availableBusinessIds={availableBusinessIds}
                    catalogType={graph.set.catalog_type}
                    defaultModuleId={graph.set.module_id}
                    defaultTargetSetId={setId}
                />
            ) : null}
        </div>
    );
}

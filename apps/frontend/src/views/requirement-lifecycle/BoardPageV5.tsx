import { useDetailArrival, sourcedUrl } from '@/lib/analytics/navigationUsage';
import { IconInfoCircle, IconUserPlus } from '@/ui/icons';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { DetailHeaderTitle } from '@/ui/DetailHeaderTitle';
import { RequirementRoleFocusTarget } from '@/components/advanced-entity/RequirementRoleFocusTarget';
import { WORKFLOW_COMPLETION_TASK_PARAM, type TaskEntryOptions } from '../requirement-workflow/taskCompletionEntry';
import { useWorkflowEntry } from '../requirement-workflow/useWorkflowEntry';
import { CopyPromptButton } from './work-item-execution-v5/CopyPromptButton';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import { useAnalyticsView } from '@/lib/analytics/AnalyticsRuntime';
import { REQUIREMENT_EVENTS } from '@/lib/analytics';
import { DetailLoadState } from '@/ui/DetailLoadState';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import { useDebounce } from 'ahooks';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Avatar as GateAvatar, Alert as GateAlert, Button as GateButton, Checkbox as GateCheckbox, Modal as GateModal, Textarea as GateTextarea, showNotification, Tooltip } from '@gate/gate-ui';
import { useAppStore } from '@/store/useAppStore';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useOnboardingStore } from '@/store/useOnboardingStore';
import { useAgentSessionStore } from '@/views/codrive-agent/store/agentSessionStore';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';

import { useRequirementTemplateOptionsQuery, usePatchCardMutation, usePatchCardScheduleMutation, usePatchRequirementMutation, useRequirementQuery, useTerminateRequirementMutation, useTerminateAndCreateRequirementMutation, useStartRequirementMutation, useCompleteCardMutation, useUsersQuery, useRollbackCardMutation, useRollbackPreviewQuery, type RollbackReason } from '@/api/requirementApi';
import {
    getEditableBusinessTreeCascaderOptions,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { useRolesQuery } from '@/api/rolesApi';
import { useTemplateDetailQuery, type TemplateDetail } from '@/api/requirementTemplateApi';
import { fetchWorkItem, useWorkItemsQuery } from '@/api/workItemsApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { useRealtime } from '@/hooks/useRealtime';
import { useDocumentTitle } from '@/views/navigation';
import type { CardDefinition, CardSeries, Requirement, RoleParticipants, WorkItem, WorkflowCardRole, WorkflowCardState } from '@/types/requirementWorkflow';
import { request } from '@/utils/request';
import { copyText } from '@/utils/clipboard';
import { isRequirementFrozen, isRequirementTerminated } from './requirementLifecycle';
import { RollbackCardModal } from '@/views/requirement-lifecycle/RollbackCardModal';
import { appMessage } from '@/utils/appMessage';
import { showErrorToast } from '@/utils/errorToast';
import {
    TERMINATE_AND_CREATE_REQUIREMENT_CONFIRM_LABEL,
    TERMINATE_AND_CREATE_REQUIREMENT_LABEL,
} from './constants';
import { RequirementScheduleFlow } from './RequirementScheduleFlow';
import { findTypeSwitchSelectionCard } from './requirementTypeSwitchSelection';
import { usePostCompletionTaskWarnings } from './usePostCompletionTaskWarnings';
import { TaskManagementPanelV5 } from './TaskManagementPanelV5';
import { RequirementDescriptionPanelV5 } from './RequirementDescriptionPanelV5';
import { RequirementTranslationPanelV5 } from './RequirementTranslationPanelV5';
import { RequirementTranslationErrorBoundary } from './RequirementTranslationErrorBoundary';
import { RequirementDocumentsPanelV5 } from './RequirementDocumentsPanelV5';
import { RequirementBugPanelV5 } from './RequirementBugPanelV5';
import { resolveRequirementActiveNodeTitle } from './requirementDetailStatusDisplay';
import { CollabChatField, usePendingSave } from '@/components/collab-chat';
import { RequirementDetailSidebarV5, RequirementSecurityAcceptanceSidebarSection, RequirementWatcherSidebarSection, SidebarGroup } from './RequirementDetailSidebarV5';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';
import { RequirementCopyLinkIcon } from './RequirementCopyLinkIcon';
import { DetailNumberCopy, copyDetailNumber } from './DetailNumberCopy';
import './detailHeaderTitle.css';
import { ParticipantRoleRemoveButton } from '@/components/properties/ParticipantRoleRemoveButton';
import { RequirementCopyIcon } from './RequirementCopyIcon';
import { RequirementRestartIcon } from './RequirementRestartIcon';
import { RequirementDeleteIcon } from './RequirementDeleteIcon';
import { WorkItemDrawerActions } from './work-item-execution-v5/WorkItemDrawerActions';
import { RequirementDetailV5Layout, RequirementPropertiesToggle } from './RequirementDetailV5Layout';
import { NimbusApplicationsLinkButton, NimbusIcon, openRequirementNimbusApplications } from './NimbusApplicationsLinkButton';
import {
    ACCEPTANCE_DOCUMENT_VIEW_PARAM,
    REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM,
    attachRequirementReturnTo,
    buildRequirementDetailFullPagePath,
    buildRequirementWorkItemExecutionPath,
    mergeRequirementDrawerShareSearchParams,
    readOpenedRequirementId,
    readRequirementExecutionWorkItemId,
    resolveCanonicalRequirementSpaceId,
} from './requirementDetailPreview';
import { WorkItemExecutionViewV5 } from './work-item-execution-v5';
import { useNarrowViewportSidebarCollapse } from './useNarrowViewportSidebarCollapse';
import { isAcceptanceWorkItem, isQuickOptimizationDirectCompletionWorkItem } from '@/api/acceptanceReportApi';
import { AcceptanceReportView, type AcceptanceCloseGuard } from './acceptance-report/AcceptanceReportView';
import {
    findRequirementNodeByCode,
    resolveSelectedRequirementNodeId,
} from './taskManagementDraft';
import {
    buildRequirementActiveRoleKeys,
    getRequirementFlowCardRoleKeys,
    isTranslationFlowCard,
    shouldShowRequirementFlowCard,
} from './flowVisibility';
import {
    buildAddableRequirementParticipantRoles,
    buildArtifactProtectedRequirementParticipantRoleKeys,
    buildParticipantDraftStateFromRequirement,
    buildRequirementParticipantMembers,
    buildRequirementParticipantRoleNodeCounts,
    buildTaskLinkedParticipantRoleKeys,
    hasRequirementParticipantDraftChanges,
    isRequirementWatcherMemberGroup,
} from './participantMembers';
import {
    collectSkippableFlowCards,
    filterSkippedFlowCards,
} from './flowSkipControls';
import { RequirementFlowSkipControls } from './RequirementFlowSkipControls';
import { RegionalFlowControls } from './RegionalFlowControls';
import { resolveRegionalScheduleDefaultNode } from './regionalRequirementModel';
import {
    buildRequirementReviewFlowNodes,
    getRequirementReviewTypeForFlowNodeId,
    REQUIREMENT_INFO_REVIEW,
    resolveWorkItemFlowNodeId,
    shouldBlockPDReviewFlowTarget,
} from './requirementReviewFlow';
import { PopupMenu, RightDrawer, SidebarUserOptionRow, SidebarUserSelect } from '@/ui';
import { useDrawerDismissLayer } from '@/ui/RightDrawer';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { useRequirementDeleteAction } from './useRequirementDeleteAction';
import { useBlockRequirementRead } from '@/api/requirementDeletion';
import { RequirementConfirmDialogV5 } from './RequirementConfirmDialogV5';
import { useMeasuredPopoverWidth } from './useMeasuredPopoverWidth';
import {
    findMissingRequiredRequirementParticipantRole,
    isRegularRequirementTemplate,
    getParticipantRoleIdentity,
    getRequirementParticipantRoleLabel,
    INITIAL_REQUIREMENT_PARTICIPANT_ROLES,
    isRequirementParticipantRoleRemovable,
} from '@/constants/roleConfig';
import { matchesDefaultTaskRuleLocation } from './requirementAutoLocation';
import {
    SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
    sidebarRowInnerClass,
} from './requirementDetailSidebarRowLayout';
import { buildRequirementAgentEntity } from './requirementAgentContext';
import { CreateRequirementPage } from '@/views/requirement-create/CreateRequirementPage';
import {
    buildRequirementCopyInitialValues,
    type CreateRequirementInitialValues,
} from '@/views/requirement-create/requirementCopyModel';

const REQUIREMENT_DETAIL_MODAL_Z_INDEX = 1100;
const toDisplayRoleKey = getParticipantRoleIdentity;

function safeInternalReturnPath(value: string | null) {
    const path = value?.trim() ?? '';
    if (!path || !path.startsWith('/') || path.startsWith('//')) return '';
    return path;
}

function getCurrentUserRequirementRole(req: Requirement, userId?: string): string | undefined {
    if (!userId) return undefined;
    for (const member of req.members ?? []) {
        if (member.users?.some((user) => user.userId === userId || user.id === userId)) {
            return member.roleKey;
        }
    }
    return undefined;
}

function getAgentRequirementMembers(req: Requirement) {
    return (req.members ?? []).map((member) => ({
        role_key: member.roleKey,
        user_ids: Array.from(
            new Set(
                (member.users ?? []).flatMap((user) =>
                    [user.userId, user.id].filter(
                        (id): id is string => Boolean(id),
                    ),
                ),
            ),
        ),
    }));
}

type RequirementMembersDraftSnapshot = {
    requirementId: string;
    members: NonNullable<Requirement['members']>;
    participants: RoleParticipants;
    enabledRoleKeys: string[];
};

function normalizeUserId(value: unknown): string {
    if (value == null) return '';
    return String(value).trim();
}

function resolveParticipantDisplayName(
    value: unknown,
    label: unknown,
    labels: Record<string, string>,
): string {
    const id = normalizeUserId(value);
    const cached = id ? labels[id] : '';
    if (cached) return cached;
    if (typeof label === 'string' && label.trim()) return label.split(' (')[0];
    if (id) return id;
    return '未知用户';
}

function createEmptyRoleParticipants(): RoleParticipants {
    return {
        PM: [],
        PD: [],
        UI: [],
        DEV: [],
        QC: [],
    };
}

function buildRequirementMembersDraftSnapshot(
    requirementId: string,
    participantDraft: Record<string, string[]>,
    participantLabels: Record<string, string>,
    visibleParticipantRoles: string[],
): RequirementMembersDraftSnapshot {
    const members: NonNullable<Requirement['members']> = [];
    const participants = createEmptyRoleParticipants();
    const enabledRoleKeys = [...new Set(visibleParticipantRoles.map((roleKey) => normalizeUserId(roleKey)).filter(Boolean))];

    buildRequirementParticipantMembers(Object.keys(participantDraft), participantDraft).forEach(({ roleKey, users }) => {
        const userIds = [...new Set(users.map((userId) => normalizeUserId(userId)).filter(Boolean))];
        const names = userIds.map((userId) => participantLabels[userId] || userId);
        participants[roleKey] = names;
        members.push({
            roleKey,
            roleName: roleKey,
            users: userIds.map((userId) => ({
                userId,
                username: participantLabels[userId] || userId,
                userKey: participantLabels[userId] || userId,
            })),
        });
    });

    return { requirementId, members, participants, enabledRoleKeys };
}

const VALID_CARD_SERIES = new Set<CardSeries>(['P', 'D', 'U', 'V', 'T', 'M', 'O']);
const UNKNOWN_FLOW_PHASE_TITLE = '未分组';

function normalizeCardSeries(series: unknown, fallbackCode?: unknown): CardSeries {
    const normalized = String(series ?? '').trim().toUpperCase();
    if (VALID_CARD_SERIES.has(normalized as CardSeries)) return normalized as CardSeries;
    const [first] = Array.from(String(fallbackCode ?? '').trim().toUpperCase());
    if (VALID_CARD_SERIES.has(first as CardSeries)) return first as CardSeries;
    return 'P';
}

function splitRoleKeys(value?: string): string[] {
    return normalizeUserId(value)
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean);
}

function buildCardRoles(roleKey?: string, roleId?: string, category?: string): WorkflowCardRole[] {
    const roleKeys = [...new Set([...splitRoleKeys(category), ...splitRoleKeys(roleKey)])];
    const normalizedRoleId = normalizeUserId(roleId);
    if (roleKeys.length === 0 && !normalizedRoleId) return [];
    if (roleKeys.length === 0) {
        return [{ roleId: normalizedRoleId, roleKey: undefined, roleName: undefined }];
    }
    return roleKeys.map((key, index) => ({
        roleId: index === 0 ? normalizedRoleId || undefined : undefined,
        roleKey: key,
        roleName: key,
    }));
}

function ParticipantAvatarStack({
    users,
    maxVisible = 4,
}: {
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
    maxVisible?: number;
}) {
    const visibleUsers = users.slice(0, maxVisible);
    const hiddenCount = Math.max(0, users.length - visibleUsers.length);

    return (
        <span className="inline-flex min-w-0 items-center">
            {visibleUsers.map((user, index) => (
                <GateAvatar
                    key={user.userId}
                    size={16}
                    src={user.avatarUrl || null}
                    name={user.label}
                    rounded
                    autoContrast
                    className={`${index > 0 ? '!-ml-1' : ''} shrink-0 !border !border-solid !border-[var(--color-bg-primary,#fff)]`}
                >
                    {!user.avatarUrl && user.label.slice(0, 1)}
                </GateAvatar>
            ))}
            {hiddenCount > 0 ? (
                <span className="-ml-1 inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-full border border-solid border-[var(--color-bg-primary,#fff)] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 text-[10px] font-medium leading-4 text-[var(--color-icon-icon-secondary,#484b51)]">
                    +{hiddenCount}
                </span>
            ) : null}
        </span>
    );
}

function ParticipantPlaceholderAvatar({ readOnly, label }: { readOnly?: boolean; label: string }) {
    return (
        <span className="flex min-w-0 items-center">
            <PropertyEmptyValue field={label} readOnly={readOnly} />
        </span>
    );
}

function ParticipantUserContent({
    users, readOnly, label,
}: {
    readOnly?: boolean; label: string;
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
}) {
    return users.length > 0 ? <ParticipantAvatarStack users={users} /> : <ParticipantPlaceholderAvatar readOnly={readOnly} label={label} />;
}

function ParticipantRoleChip({
    roleKey,
    readOnly,
    protectedRole,
    regularTemplate,
    onDelete,
}: {
    roleKey: string;
    readOnly?: boolean;
    protectedRole?: boolean;
    regularTemplate?: boolean;
    onDelete?: () => void;
}) {
    if (!readOnly && isRequirementParticipantRoleRemovable(roleKey, regularTemplate)) {
        return (
            <ParticipantRoleRemoveButton
                roleLabel={getRequirementParticipantRoleLabel(roleKey)}
                tooltip={protectedRole ? '该角色下已有产物，仅可调整成员，不可删除角色' : '删除角色'}
                onRemove={onDelete}
            />
        );
    }
    return null;
}



function rememberCardDefinitionKeys(map: Map<string, CardDefinition>, def: CardDefinition) {
    [
        def.id,
        def.cardId,
        def.nodeCode,
        def.nodeId,
        def.requirementNodeId,
    ].forEach((key) => {
        const normalized = normalizeUserId(key);
        if (normalized) map.set(normalized, def);
    });
}

function buildTemplateCardDefinitions(template: TemplateDetail | undefined): CardDefinition[] {
    const defs: CardDefinition[] = [];
    for (const phase of template?.phases ?? []) {
        for (const node of phase.nodes ?? []) {
            const cardId = normalizeUserId(node.nodeCode) || normalizeUserId(node.id);
            if (!cardId) continue;
            const roleKey = normalizeUserId(node.roleKey);
            defs.push({
                id: cardId,
                cardId,
                nodeCode: node.nodeCode,
                series: normalizeCardSeries(node.series, node.nodeCode),
                title: node.title || cardId,
                phaseIndex: node.phaseOrder ?? phase.phaseOrder ?? 0,
                phaseTitle: node.phaseName || phase.phaseName || UNKNOWN_FLOW_PHASE_TITLE,
                sortOrder: node.sortOrder,
                canSkip: node.canSkip,
                skipTaskGeneration: node.skipTaskGeneration,
                roleKey: roleKey || undefined,
                roles: buildCardRoles(roleKey, node.roleId, node.category),
                defaultTaskRules: node.defaultTaskRules,
            });
        }
    }
    return defs;
}

function mergeWorkItemCardDefinitions(defs: CardDefinition[], workItems: WorkItem[]): CardDefinition[] {
    const next = [...defs];
    const byKey = new Map<string, CardDefinition>();
    next.forEach((def) => rememberCardDefinitionKeys(byKey, def));

    const phaseBySeries = new Map<CardSeries, { title: string; order: number }>();
    for (const def of next) {
        const series = normalizeCardSeries(def.series, def.nodeCode || def.id);
        if (!phaseBySeries.has(series)) {
            phaseBySeries.set(series, { title: def.phaseTitle, order: def.phaseIndex ?? 0 });
        }
    }

    for (const item of workItems) {
        const cardId = normalizeUserId(item.nodeCode) || normalizeUserId(item.requirementNodeId);
        if (!cardId) continue;
        const existing = byKey.get(cardId) || byKey.get(normalizeUserId(item.requirementNodeId));
        if (existing) {
            if (!existing.requirementNodeId && item.requirementNodeId) existing.requirementNodeId = item.requirementNodeId;
            if (!existing.nodeCode && item.nodeCode) existing.nodeCode = item.nodeCode;
            if (!existing.roleKey && item.roleKey) existing.roleKey = item.roleKey;
            if ((!existing.roles || existing.roles.length === 0) && item.roleKey) {
                existing.roles = buildCardRoles(item.roleKey);
            }
            rememberCardDefinitionKeys(byKey, existing);
            continue;
        }

        const series = normalizeCardSeries('', item.nodeCode);
        const phaseMeta = phaseBySeries.get(series);
        const def: CardDefinition = {
            id: cardId,
            cardId,
            nodeCode: item.nodeCode,
            requirementNodeId: item.requirementNodeId,
            series,
            title: item.nodeTitle || item.title || cardId,
            phaseIndex: phaseMeta?.order ?? Number.MAX_SAFE_INTEGER,
            phaseTitle: phaseMeta?.title ?? UNKNOWN_FLOW_PHASE_TITLE,
            sortOrder: Number.MAX_SAFE_INTEGER,
            canSkip: false,
            roleKey: item.roleKey || undefined,
            roles: buildCardRoles(item.roleKey),
        };
        next.push(def);
        rememberCardDefinitionKeys(byKey, def);
    }

    return next;
}

export function RequirementMembersTab({
    req,
    patchReq,
    onDraftChange,
    artifactProtectedRoleKeys,
    roleLinkedNodeCounts,
    taskLinkedRoleKeys,
    onParticipantSave,
}: {
    req: Requirement;
    patchReq: ReturnType<typeof usePatchRequirementMutation>;
    onDraftChange?: (snapshot: RequirementMembersDraftSnapshot | null) => void;
    artifactProtectedRoleKeys?: string[];
    roleLinkedNodeCounts?: Record<string, number>;
    taskLinkedRoleKeys?: string[];
    /** 下拉关闭时发起的保存交给外层，协作群建群前要等它 */
    onParticipantSave?: (saving: Promise<boolean>) => void;
}) {
    const readOnly = isRequirementTerminated(req);
    const queryClient = useQueryClient();
    const [participantSearchInput, setParticipantSearchInput] = useState('');
    const debouncedParticipantKeyword = useDebounce(participantSearchInput, { wait: 300 });
    const [participantDraft, setParticipantDraft] = useState<Record<string, string[]>>({});
    const [participantLabels, setParticipantLabels] = useState<Record<string, string>>({});
    const [participantAvatars, setParticipantAvatars] = useState<Record<string, string>>({});
    const [visibleParticipantRoles, setVisibleParticipantRoles] = useState<string[]>([]);
    const [participantDraftRequirementId, setParticipantDraftRequirementId] = useState('');
    const [editingParticipantRole, setEditingParticipantRole] = useState<string | null>(null);
    const [participantDropdownRole, setParticipantDropdownRole] = useState<string | null>(null);
    const [pendingDeleteRoleKey, setPendingDeleteRoleKey] = useState<string | null>(null);
    /** 跨搜索/分页缓存，避免已选用户不在当前 options 时丢失头像与展示名 */
    const loadedParticipantLabelsRef = useRef<Map<string, string>>(new Map());
    const loadedParticipantAvatarsRef = useRef<Map<string, string>>(new Map());
    const participantDraftRef = useRef<Record<string, string[]>>({});
    const visibleParticipantRolesRef = useRef<string[]>([]);
    const keepParticipantDropdownOpenRef = useRef(false);
    const participantTriggerRefs = useRef(new Map<string, HTMLButtonElement>());
    const participantSavingRef = useRef(false);
    const participantEditingRoleRef = useRef<string | null>(null);
    const participantFailedRoleRef = useRef<string | null>(null);
    const [participantSaving, setParticipantSaving] = useState(false);
    useDrawerDismissLayer(Boolean(editingParticipantRole));
    const [participantSaveError, setParticipantSaveError] = useState('');
    const { targetRef: participantEditorRef } = useMeasuredPopoverWidth<HTMLDivElement>();
    const { data: templateOptions } = useRequirementTemplateOptionsQuery();
    const regularTemplate = isRegularRequirementTemplate(req.templateId, templateOptions?.regularTemplateId);
    const patchCardSchedule = usePatchCardScheduleMutation(req.id);
    const { data: rolesCatalog = [] } = useRolesQuery();
    const { data: participantPagedUsersData, isLoading: isParticipantPagedUsersLoading } = useUsersQuery(
        { status: 'ACTIVE', page: 1, pageSize: 20 },
    );
    const participantKeyword = debouncedParticipantKeyword.trim();
    const hasParticipantKeyword = participantKeyword.length > 0;
    const { data: participantSearchedUsersData, isFetching: isParticipantSearchFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: participantKeyword },
        { enabled: hasParticipantKeyword },
    );

    const roleCatalogMap = useMemo(
        () => new Map(rolesCatalog.map((role) => [role.roleKey, role])),
        [rolesCatalog],
    );
    const { orderOptions: orderParticipantOptions, rememberPicks: rememberParticipantPicks } = useUserPickerOrder();
    const participantOptions = useMemo(() => {
        const list = hasParticipantKeyword ? participantSearchedUsersData?.list : participantPagedUsersData?.list;
        const fromApi = (list ?? []).map((u) => {
            const cachedAvatar =
                loadedParticipantAvatarsRef.current.get(u.id)
                || participantAvatars[u.id]
                || undefined;
            return {
                value: u.id,
                label: `${u.username} (${u.userKey}${u.department ? ` · ${u.department}` : ''})`,
                // 接口头像优先；缺失时回退 members/历史缓存，避免搜索后已选用户丢头像
                avatarUrl: u.avatarUrl || cachedAvatar || undefined,
            };
        });
        fromApi.forEach(({ value, label, avatarUrl }) => {
            if (!value) return;
            loadedParticipantLabelsRef.current.set(value, label);
            if (avatarUrl) loadedParticipantAvatarsRef.current.set(value, avatarUrl);
        });
        const byValue = new Map(fromApi.map((item) => [item.value, item]));
        Object.values(participantDraft).flat().forEach((userId) => {
            if (!userId || byValue.has(userId)) return;
            const name =
                loadedParticipantLabelsRef.current.get(userId)
                || participantLabels[userId]
                || userId;
            const avatarUrl =
                loadedParticipantAvatarsRef.current.get(userId)
                || participantAvatars[userId]
                || undefined;
            byValue.set(userId, { value: userId, label: name, avatarUrl });
        });
        return orderParticipantOptions(Array.from(byValue.values()), { searching: hasParticipantKeyword });
    }, [hasParticipantKeyword, orderParticipantOptions, participantPagedUsersData?.list, participantSearchedUsersData?.list, participantDraft, participantLabels, participantAvatars]);
    const participantSelectLoading = hasParticipantKeyword ? isParticipantSearchFetching : isParticipantPagedUsersLoading;

    const participantRows = useMemo(() => {
        const roleOrder = INITIAL_REQUIREMENT_PARTICIPANT_ROLES.map((item) => item.role);
        const displayRoleOrder = roleOrder.map((role) => toDisplayRoleKey(role));
        const orderMap = new Map<string, number>(displayRoleOrder.map((key, idx) => [key, idx]));
        const categoryOrder: string[] = ['PMO', 'PM', 'PD', 'DEV', 'QC', 'UI', 'OPS', 'TS', 'ADMIN', 'OTHER'];
        const getCategoryOrder = (roleKey: string) => {
            const category = (roleCatalogMap.get(roleKey)?.category || roleKey || 'OTHER').toUpperCase();
            const index = categoryOrder.indexOf(category);
            return index === -1 ? Number.MAX_SAFE_INTEGER : index;
        };
        return Array.from(new Set(visibleParticipantRoles))
            .sort((a, b) => {
                const categoryDiff = getCategoryOrder(a) - getCategoryOrder(b);
                if (categoryDiff !== 0) return categoryDiff;
                const oa = orderMap.get(a);
                const ob = orderMap.get(b);
                if (oa != null && ob != null) return oa - ob;
                if (oa != null) return -1;
                if (ob != null) return 1;
                return a.localeCompare(b);
            });
    }, [visibleParticipantRoles, roleCatalogMap]);

    const addableParticipantRoles = useMemo(() => {
        return buildAddableRequirementParticipantRoles({
            rolesCatalog,
            visibleParticipantRoles,
            toDisplayRoleKey,
        });
    }, [rolesCatalog, visibleParticipantRoles]);

    const nodeLinkedRoleKeys = taskLinkedRoleKeys ?? Object.keys(roleLinkedNodeCounts ?? {})
        .filter((roleKey) => (roleLinkedNodeCounts?.[roleKey] ?? 0) > 0);
    const taskRoles = new Set(nodeLinkedRoleKeys.map(toDisplayRoleKey));
    taskRoles.delete('PMO');
    const editingRoleCreatesTasks = editingParticipantRole && taskRoles.has(editingParticipantRole);

    const artifactProtectedRoleSet = useMemo(() => (
        new Set((artifactProtectedRoleKeys ?? []).map((roleKey) => toDisplayRoleKey(roleKey)).filter(Boolean))
    ), [artifactProtectedRoleKeys]);

    useRequirementDetailEditReset(() => {
        if (participantEditingRoleRef.current) void commitParticipantRole(false);
    });

    useEffect(() => {
        if (readOnly) {
            setEditingParticipantRole(null);
            setParticipantDropdownRole(null);
        }
    }, [readOnly]);

    useEffect(() => {
        participantDraftRef.current = participantDraft;
    }, [participantDraft]);

    useEffect(() => {
        visibleParticipantRolesRef.current = visibleParticipantRoles;
    }, [visibleParticipantRoles]);

    useEffect(() => {
        if (participantSavingRef.current || participantFailedRoleRef.current) return;
        const nextState = buildParticipantDraftStateFromRequirement({
            members: req.members,
            enabledRoleKeys: req.enabledRoleKeys,
            fallbackRoleKeys: INITIAL_REQUIREMENT_PARTICIPANT_ROLES.map((item) => item.role),
            toDisplayRoleKey,
        });
        nextState.visibleRoles.forEach((roleKey) => {
            const users = nextState.draft[roleKey] ?? [];
            users.forEach((userId) => {
                const username = nextState.labels[userId];
                if (username) loadedParticipantLabelsRef.current.set(userId, username);
                const avatarUrl = nextState.avatars[userId];
                if (avatarUrl) loadedParticipantAvatarsRef.current.set(userId, avatarUrl);
            });
        });
        setParticipantDraft(nextState.draft);
        setParticipantLabels((prev) => ({ ...prev, ...nextState.labels }));
        setParticipantAvatars((prev) => ({ ...prev, ...nextState.avatars }));
        setVisibleParticipantRoles(nextState.visibleRoles);
        participantDraftRef.current = nextState.draft;
        visibleParticipantRolesRef.current = nextState.visibleRoles;
        setParticipantDraftRequirementId(req.id);
    }, [req.enabledRoleKeys, req.members]);

    const restoreParticipantDraftFromRequirement = useCallback(() => {
        const nextState = buildParticipantDraftStateFromRequirement({
            members: req.members,
            enabledRoleKeys: req.enabledRoleKeys,
            fallbackRoleKeys: INITIAL_REQUIREMENT_PARTICIPANT_ROLES.map((item) => item.role),
            toDisplayRoleKey,
        });
        setParticipantDraft(nextState.draft);
        setVisibleParticipantRoles(nextState.visibleRoles);
        participantDraftRef.current = nextState.draft;
        visibleParticipantRolesRef.current = nextState.visibleRoles;
        setParticipantLabels((prev) => ({ ...prev, ...nextState.labels }));
        setParticipantAvatars((prev) => ({ ...prev, ...nextState.avatars }));
    }, [req.enabledRoleKeys, req.members]);

    useEffect(() => {
        if (!onDraftChange || participantDraftRequirementId !== req.id) return;
        onDraftChange(buildRequirementMembersDraftSnapshot(req.id, participantDraft, participantLabels, visibleParticipantRoles));
    }, [onDraftChange, participantDraft, participantDraftRequirementId, participantLabels, req.id, visibleParticipantRoles]);

    useEffect(() => () => {
        onDraftChange?.(null);
    }, [onDraftChange]);

    const refetchRequirementWorkItems = async () => {
        await queryClient.refetchQueries({
            predicate: (query) => {
                const [scope, params] = query.queryKey;
                return scope === 'work-items'
                    && typeof params === 'object'
                    && params !== null
                    && 'requirementId' in params
                    && params.requirementId === req.id;
            },
            type: 'active',
        });
    };

    const applyParticipantDraftState = (
        nextDraft: Record<string, string[]>,
        nextVisibleRoles: string[],
    ) => {
        setVisibleParticipantRoles(nextVisibleRoles);
        setParticipantDraft(nextDraft);
        visibleParticipantRolesRef.current = nextVisibleRoles;
        participantDraftRef.current = nextDraft;
    };

    const handleDeleteParticipantRole = (roleKey: string) => {
        if (readOnly) return;
        if (!isRequirementParticipantRoleRemovable(roleKey, regularTemplate)) return;
        if (artifactProtectedRoleSet.has(roleKey)) {
            showNotification({ type: 'warning', message: '该角色下已有产物，仅可调整成员，不可删除角色' });
            return;
        }
        setPendingDeleteRoleKey(roleKey);
    };

    const handleConfirmDeleteParticipantRole = async () => {
        if (!pendingDeleteRoleKey) return;
        const roleKey = pendingDeleteRoleKey;
        if (!isRequirementParticipantRoleRemovable(roleKey, regularTemplate)) {
            setPendingDeleteRoleKey(null);
            return;
        }
        const nextVisibleRoles = visibleParticipantRoles.filter((item) => item !== roleKey);
        const nextDraft = { ...participantDraft };
        delete nextDraft[roleKey];
        const saved = await handleSaveParticipants(nextDraft, nextVisibleRoles);
        if (saved) {
            applyParticipantDraftState(nextDraft, nextVisibleRoles);
        }
        setPendingDeleteRoleKey(null);
    };

    const syncParticipantSchedules = useMutation({
        // 同一需求的连续调整按保存顺序同步，避免较早的排期覆盖最新名单。
        scope: { id: `participant-schedules:${req.id}` },
        mutationFn: async (roleUserDelta: Map<string, { added: string[]; removed: string[] }>) => {
            let scheduleSyncFailed = false;
            for (const [cardId, cardState] of Object.entries(req.cards ?? {})) {
                const roleKeys = getRequirementFlowCardRoleKeys(cardState ?? {}, rolesCatalog);
                const roleDeltas = roleKeys
                    .map((roleKey) => roleUserDelta.get(roleKey))
                    .filter((delta): delta is { added: string[]; removed: string[] } => Boolean(delta));
                const added = [...new Set(roleDeltas.flatMap((delta) => delta.added))];
                const removed = [...new Set(roleDeltas.flatMap((delta) => delta.removed))];
                if (added.length === 0 && removed.length === 0) continue;
                try {
                    const detail = await request.get(`/api/requirements/${req.id}/cards/${cardId}`, { skipErrorToast: true });
                    const card = detail.data as { schedules?: Array<{ assigneeUserId?: string; assignee?: { id?: string }; plannedStartAt?: number | null; plannedEndAt?: number | null; estimateDays?: number | null }> };
                    const existingSchedules = card.schedules ?? [];
                    const filteredSchedules = existingSchedules.filter((item) => {
                        const assigneeUserId = item.assigneeUserId || item.assignee?.id;
                        return assigneeUserId ? !removed.includes(assigneeUserId) : true;
                    });
                    const filteredAssigneeIds = new Set(
                        filteredSchedules
                            .map((item) => item.assigneeUserId || item.assignee?.id)
                            .filter(Boolean) as string[],
                    );
                    const appendUserIds = added.filter((userId) => !filteredAssigneeIds.has(userId));
                    if (appendUserIds.length === 0 && filteredSchedules.length === existingSchedules.length) continue;
                    const schedules = [
                        ...filteredSchedules.map((item) => ({
                            assigneeUserId: item.assigneeUserId || item.assignee?.id || '',
                            ...(item.plannedStartAt != null ? { plannedStartAt: item.plannedStartAt } : {}),
                            ...(item.plannedEndAt != null ? { plannedEndAt: item.plannedEndAt } : {}),
                            ...(item.estimateDays != null ? { estimateDays: item.estimateDays } : {}),
                        })).filter((item) => Boolean(item.assigneeUserId)),
                        ...appendUserIds.map((userId) => ({ assigneeUserId: userId })),
                    ];
                    await patchCardSchedule.mutateAsync({ cardId, patch: { schedules } });
                } catch {
                    scheduleSyncFailed = true;
                }
            }
            if (scheduleSyncFailed) {
                appMessage.warning('参与人员已保存，部分节点负责人同步失败', 5);
            }
        },
    });

    const handleSaveParticipants = async (
        draftOverride: Record<string, string[]> = participantDraft,
        visibleRolesOverride: string[] = visibleParticipantRoles,
    ): Promise<boolean> => {
        if (readOnly) return false;
        if (req.templateId && templateOptions?.regularTemplateId === undefined) {
            showNotification({ type: 'warning', message: '需求类型配置尚未加载，请稍后重试' });
            return false;
        }
        const missingRequiredRole = findMissingRequiredRequirementParticipantRole(draftOverride,
            req.members?.some(group => !isRequirementWatcherMemberGroup(group) && toDisplayRoleKey(group.roleKey) === 'PMO' && group.users?.some(user => user.userId))
                ? regularTemplate : false);
        if (missingRequiredRole) {
            restoreParticipantDraftFromRequirement();
            showNotification({
                type: 'warning',
                message: missingRequiredRole === 'PMO' ? '请选择PMO参与人' : `请选择 ${getRequirementParticipantRoleLabel(missingRequiredRole)} 参与人`,
            });
            return false;
        }
        const baselineByDisplayRole = new Map<string, Set<string>>();
        for (const group of req.members ?? []) {
            if (isRequirementWatcherMemberGroup(group)) continue;
            const displayRole = toDisplayRoleKey(group.roleKey);
            const users = baselineByDisplayRole.get(displayRole) ?? new Set<string>();
            for (const user of group.users ?? []) {
                if (user.userId) users.add(user.userId);
            }
            baselineByDisplayRole.set(displayRole, users);
        }
        const nextByDisplayRole = new Map<string, Set<string>>();
        Object.entries(draftOverride).forEach(([roleKey, users]) => {
            nextByDisplayRole.set(roleKey, new Set(users.filter(Boolean)));
        });
        const baselineRoleKeys = new Set<string>([
            ...Array.from(baselineByDisplayRole.keys()),
            ...(req.enabledRoleKeys ?? []).map(toDisplayRoleKey),
        ]);
        const removedRequiredRole = Array.from(baselineRoleKeys).find((roleKey) => (
            !nextByDisplayRole.has(roleKey) && !isRequirementParticipantRoleRemovable(roleKey, regularTemplate)
        ));
        if (removedRequiredRole) {
            showNotification({ type: 'warning', message: `${getRequirementParticipantRoleLabel(removedRequiredRole)} 角色不可删除` });
            return false;
        }
        const removedProtectedRole = Array.from(baselineByDisplayRole.keys()).find((roleKey) => (
            !nextByDisplayRole.has(roleKey) && artifactProtectedRoleSet.has(roleKey)
        ));
        if (removedProtectedRole) {
            showNotification({ type: 'warning', message: '该角色下已有产物，仅可调整成员，不可删除角色' });
            return false;
        }
        const roleUserDelta = new Map<string, { added: string[]; removed: string[] }>();
        const displayRoles = new Set<string>([
            ...Array.from(baselineByDisplayRole.keys()),
            ...Array.from(nextByDisplayRole.keys()),
        ]);
        displayRoles.forEach((roleKey) => {
            // 删除角色由后端跳过对应节点，不再同步其负责人或清空排期。
            if (!nextByDisplayRole.has(roleKey)) return;
            const baseline = baselineByDisplayRole.get(roleKey) ?? new Set<string>();
            const next = nextByDisplayRole.get(roleKey) ?? new Set<string>();
            roleUserDelta.set(roleKey, {
                added: Array.from(next).filter((userId) => !baseline.has(userId)),
                removed: Array.from(baseline).filter((userId) => !next.has(userId)),
            });
        });

        const hasRoleDelta = Array.from(roleUserDelta.values()).some((delta) => delta.added.length > 0 || delta.removed.length > 0);
        const hasStructuralChanges = hasRequirementParticipantDraftChanges({
            baselineMembers: req.members,
            participantDraft: draftOverride,
            visibleParticipantRoles: visibleRolesOverride,
            enabledRoleKeys: req.enabledRoleKeys,
            toDisplayRoleKey,
        });
        if (!hasRoleDelta && !hasStructuralChanges) {
            return true;
        }

        const members = buildRequirementParticipantMembers(visibleRolesOverride, draftOverride);
        try {
            await patchReq.mutateAsync({ members } as unknown as Partial<Requirement>);
        } catch {
            // 后端失败时回滚本地 draft，避免流程图 / 侧栏继续应用未落库变更
            restoreParticipantDraftFromRequirement();
            return false;
        }
        void refetchRequirementWorkItems();

        if (!hasRoleDelta) {
            appMessage.success('参与人员已保存');
            return true;
        }

        const deltas = Array.from(roleUserDelta.values());
        let message = '参与人已更新';
        if (deltas.every((delta) => delta.removed.length === 0)) message = '已添加参与人';
        else if (deltas.every((delta) => delta.added.length === 0)) message = '已移除参与人';

        const taskDeltas = Array.from(taskRoles, (roleKey) => roleUserDelta.get(roleKey));
        const createsTasks = taskDeltas.some((delta) => delta?.added.length);
        const removesTasks = taskDeltas.some((delta) => delta?.removed.length);
        if (createsTasks && removesTasks) message += '，并为新成员创建关联任务，同时删除原成员的关联任务';
        else if (createsTasks) message += '，并创建关联任务';
        else if (removesTasks) message += '，并删除关联任务';
        appMessage.success(message, 5);
        syncParticipantSchedules.mutate(roleUserDelta);
        return true;
    };

    const rememberParticipantOptions = useCallback((options: typeof participantOptions) => {
        setParticipantLabels((prev) => {
            const next = { ...prev };
            options.forEach((opt) => {
                const displayName = resolveParticipantDisplayName(opt.value, opt.label, next);
                const id = normalizeUserId(opt.value);
                if (id) {
                    next[id] = displayName;
                    loadedParticipantLabelsRef.current.set(id, displayName);
                }
            });
            return next;
        });
        setParticipantAvatars((prev) => {
            const next = { ...prev };
            options.forEach((opt) => {
                if (opt.avatarUrl && opt.value) {
                    const id = normalizeUserId(opt.value);
                    if (id) {
                        next[id] = opt.avatarUrl;
                        loadedParticipantAvatarsRef.current.set(id, opt.avatarUrl);
                    }
                }
            });
            return next;
        });
    }, []);

    const resolveParticipantUserOption = useCallback((userId: string) => {
        const option = participantOptions.find((item) => item.value === userId);
        const label = resolveParticipantDisplayName(userId, option?.label, participantLabels);
        return {
            userId,
            label,
            avatarUrl: option?.avatarUrl || participantAvatars[userId],
        };
    }, [participantAvatars, participantLabels, participantOptions]);

    const updateParticipantRoleUsers = useCallback((roleKey: string, userIds: string[]) => {
        const normalizedIds = [...new Set(userIds.map((id) => normalizeUserId(id)).filter(Boolean))];
        const nextDraft = {
            ...participantDraft,
            [roleKey]: normalizedIds,
        };
        setParticipantDraft(nextDraft);
        participantDraftRef.current = nextDraft;
        rememberParticipantOptions(participantOptions);
        return nextDraft;
    }, [participantDraft, participantOptions, rememberParticipantOptions]);

    const closeParticipantEditing = (restoreFocus = true) => {
        const role = participantEditingRoleRef.current;
        participantEditingRoleRef.current = null;
        setEditingParticipantRole(null);
        setParticipantDropdownRole(null);
        setParticipantSearchInput('');
        setParticipantSaveError('');
        if (restoreFocus && role) requestAnimationFrame(() => {
            if (document.activeElement === document.body) participantTriggerRefs.current.get(role)?.focus();
        });
    };
    const commitParticipantRole = async (restoreFocus = true) => {
        const role = participantEditingRoleRef.current ?? participantFailedRoleRef.current;
        if (!role) return true;
        if (readOnly || participantSavingRef.current) return false;
        const draft = participantDraftRef.current;
        participantSavingRef.current = true;
        setParticipantSaving(true);
        setParticipantSaveError('');
        closeParticipantEditing(restoreFocus);
        participantFailedRoleRef.current = null;
        try {
            const saving = handleSaveParticipants(draft, visibleParticipantRolesRef.current);
            onParticipantSave?.(saving);
            const saved = await saving;
            if (!saved) {
                participantFailedRoleRef.current = role;
                // Retain the failed choice for correction or retry without reopening the menu.
                setParticipantDraft(draft); participantDraftRef.current = draft;
                setParticipantSaveError('未保存，请检查人员选择后重试');
            }
            return saved;
        } catch {
            participantFailedRoleRef.current = role;
            setParticipantDraft(draft); participantDraftRef.current = draft;
            setParticipantSaveError('保存失败，请重试');
            return false;
        } finally { participantSavingRef.current = false; setParticipantSaving(false); }
    };

    const startParticipantRoleEditing = async (roleKey: string) => {
        if (readOnly || participantSavingRef.current) return;
        if (participantEditingRoleRef.current && !(await commitParticipantRole(false))) return;
        notifyRequirementDetailEditStart();
        setParticipantSearchInput('');
        setParticipantSaveError('');
        participantEditingRoleRef.current = roleKey;
        setEditingParticipantRole(roleKey);
        setParticipantDropdownRole(roleKey);
    };

    const handleAddParticipantRole = async (roleKey: string) => {
        if (readOnly) return;
        const normalizedRoleKey = String(roleKey || '').trim();
        if (!normalizedRoleKey || visibleParticipantRoles.includes(normalizedRoleKey)) return;
        notifyRequirementDetailEditStart();
        setEditingParticipantRole(null);
        setParticipantDropdownRole(null);
        const nextVisibleRoles = Array.from(new Set([...visibleParticipantRoles, normalizedRoleKey]));
        const nextDraft = {
            ...participantDraft,
            [normalizedRoleKey]: participantDraft[normalizedRoleKey] ?? [],
        };
        const missingRequiredRole = findMissingRequiredRequirementParticipantRole(nextDraft);
        if (missingRequiredRole === normalizedRoleKey) {
            applyParticipantDraftState(nextDraft, nextVisibleRoles);
            setParticipantSearchInput('');
            participantEditingRoleRef.current = normalizedRoleKey;
            setEditingParticipantRole(normalizedRoleKey);
            setParticipantDropdownRole(normalizedRoleKey);
            return;
        }
        const saved = await handleSaveParticipants(nextDraft, nextVisibleRoles);
        if (!saved) return;
        applyParticipantDraftState(nextDraft, nextVisibleRoles);
    };

    return (
        <div className="p-0" data-requirement-participants data-participants-ready={participantDraftRequirementId === req.id}>
            <SidebarGroup title="参与人员">
                <div className="flex flex-col gap-1">
                    {participantRows.map((roleKey) => {
                        const selectedIds = participantDraft[roleKey] ?? [];
                        const selectedUsers = selectedIds.map(resolveParticipantUserOption);
                        const orderedParticipantUsers = orderParticipantOptions(
                            [
                                ...participantOptions.map((option) => ({
                                    value: option.value,
                                    label: resolveParticipantDisplayName(option.value, option.label, participantLabels),
                                    avatarUrl: option.avatarUrl,
                                })),
                                ...selectedUsers.map((user) => ({ value: user.userId, label: user.label, avatarUrl: user.avatarUrl })),
                            ],
                            { selectedIds, searching: hasParticipantKeyword },
                        );
                        const participantSelectOptions = orderedParticipantUsers.map(({ value, label }) => ({ value, label }));
                        const editing = editingParticipantRole === roleKey;
                        return (
                        <div key={roleKey} data-participant-role={roleKey} className="flex min-h-[28px] w-full min-w-0 items-center">
                            <span className="flex w-[72px] shrink-0 items-center text-[11px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                                {getRequirementParticipantRoleLabel(roleKey)}
                            </span>
                            <PropertyMembersPreview
                                users={selectedUsers}
                                readOnly={readOnly}
                                disabled={editing}
                                className="flex min-w-0 flex-1"
                            >
                                {editing && !readOnly ? (
                                    <div
                                        ref={participantEditorRef}
                                        onKeyDownCapture={(event) => {
                                            if (event.key !== 'Escape' || event.nativeEvent.isComposing) return;
                                            event.preventDefault(); event.stopPropagation(); void commitParticipantRole();
                                        }}
                                        data-editing=""
                                        className={sidebarRowInnerClass({
                                            editing: true,
                                            className: 'group/sidebar-field relative min-w-0 flex-1',
                                        })}
                                    >
                                        <div className="relative min-w-0 flex-1">
                                            <div className="pointer-events-none relative z-[2] flex min-w-0 items-center overflow-hidden">
                                                <ParticipantUserContent users={selectedUsers} readOnly={readOnly} label={`${getRequirementParticipantRoleLabel(roleKey)}参与人`} />
                                            </div>
                                            <div className="absolute inset-0 z-[1]">
                                                <SidebarUserSelect
                                                    appearance="mirror"
                                                    disabled={participantSaving}
                                                    value={null}
                                                    data={participantSelectOptions}
                                                    footerSection={editingRoleCreatesTasks ? (
                                                        <p className="m-0 flex items-center gap-1.5 px-3 py-1.5 text-[11px] font-normal leading-[16px] text-[var(--color-text-text-tertiary)]">
                                                            <IconInfoCircle size={14} stroke={1.5} className="shrink-0" aria-hidden="true" />
                                                            <span>分配参与人，会自动调整排期（创建/删除）任务</span>
                                                        </p>
                                                    ) : undefined}
                                                    searchPlaceholder="搜索成员"
                                                    emptyLabel="暂无匹配成员"
                                                    dropdownOpened={participantDropdownRole === roleKey}
                                                    popoverWidth={200}
                                                    withinPortal
                                                    zIndex={1600}
                                                    loading={participantSelectLoading}
                                                    searchBoxLoading={participantSelectLoading}
                                                    placeholder=""
                                                    className="h-full w-full cursor-pointer [&_*]:cursor-pointer"
                                                    noDefaultCheckIcon
                                                    classNames={{ dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS }}
                                                    renderOption={({ option }) => {
                                                        const optionValue = typeof option === 'string' ? option : option.value;
                                                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                                                        const data = participantOptions.find((item) => item.value === optionValue);
                                                        const selectedUser = selectedUsers.find((user) => user.userId === optionValue);
                                                        const label = data ? resolveParticipantDisplayName(data.value, data.label, participantLabels) : optionLabel;
                                                        const selected = selectedIds.includes(optionValue);
                                                        return (
                                                            <SidebarUserOptionRow
                                                                avatarUrl={data?.avatarUrl || selectedUser?.avatarUrl}
                                                                label={label}
                                                                trailing={(
                                                                    <GateCheckbox
                                                                        size={16}
                                                                        checked={selected}
                                                                        readOnly
                                                                        className="pointer-events-none ml-auto shrink-0"
                                                                    />
                                                                )}
                                                            />
                                                        );
                                                    }}
                                                    onSearchChange={setParticipantSearchInput}
                                                    onChange={(value: string | null) => {
                                                        if (!value) return;
                                                        keepParticipantDropdownOpenRef.current = true;
                                                        if (!selectedIds.includes(value)) {
                                                            rememberParticipantPicks([value], orderedParticipantUsers);
                                                        }
                                                        updateParticipantRoleUsers(
                                                            roleKey,
                                                            selectedIds.includes(value)
                                                                ? selectedIds.filter((id) => id !== value)
                                                                : [...selectedIds, value],
                                                        );
                                                        setParticipantDropdownRole(roleKey);
                                                    }}
                                                    onDropdownOpen={() => setParticipantDropdownRole(roleKey)}
                                                    onDropdownClose={() => {
                                                        if (keepParticipantDropdownOpenRef.current) {
                                                            keepParticipantDropdownOpenRef.current = false;
                                                            window.setTimeout(() => setParticipantDropdownRole(roleKey), 0);
                                                            return;
                                                        }
                                                        void commitParticipantRole(false);
                                                    }}
                                                />
                                            </div>
                                        </div>
                                    </div>
                                ) : readOnly ? (
                                    <span className="flex h-6 min-w-0 flex-1 items-center gap-1 rounded-full px-2">
                                        <span className="flex min-w-0 flex-1 items-center overflow-hidden">
                                            <ParticipantUserContent users={selectedUsers} readOnly={readOnly} label={`${getRequirementParticipantRoleLabel(roleKey)}参与人`} />
                                        </span>
                                    </span>
                                ) : (
                                    <button
                                        type="button"
                                        className="group/sidebar-field w-full min-w-0 flex-1 border-0 bg-transparent p-0 text-left cursor-pointer"
                                        aria-label={`编辑${getRequirementParticipantRoleLabel(roleKey)}参与人`}
                                        ref={node => { if (node) participantTriggerRefs.current.set(roleKey, node); else participantTriggerRefs.current.delete(roleKey); }}
                                        onClick={() => startParticipantRoleEditing(roleKey)}
                                    >
                                        <span className={sidebarRowInnerClass({ interactive: true, className: 'min-w-0 flex-1' })}>
                                            <span className="flex min-w-0 flex-1 items-center overflow-hidden">
                                                <ParticipantUserContent users={selectedUsers} readOnly={readOnly} label={`${getRequirementParticipantRoleLabel(roleKey)}参与人`} />
                                            </span>
                                        </span>
                                    </button>
                                )}
                            </PropertyMembersPreview>
                            <ParticipantRoleChip
                                roleKey={roleKey}
                                regularTemplate={regularTemplate}
                                readOnly={readOnly}
                                protectedRole={artifactProtectedRoleSet.has(roleKey)}
                                onDelete={() => handleDeleteParticipantRole(roleKey)}
                            />
                        </div>
                    );
                    })}
                </div>
                <PropertySelectionFeedback saving={participantSaving} error={participantSaveError} onRetry={() => void commitParticipantRole(false)} />
                <RequirementWatcherSidebarSection requirement={req} />
                {addableParticipantRoles.length > 0 && !readOnly ? (
                    <div className="flex min-h-6 w-full items-center py-0.5">
                        <Tooltip label="添加角色"><span className="inline-flex">
                        <PopupMenu>
                            <PopupMenu.Trigger>
                                <button
                                    type="button"
                                    className="flex size-6 items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)] cursor-pointer"
                                    aria-label="添加参与角色"
                                    onClick={() => {
                                        notifyRequirementDetailEditStart();
                                        setEditingParticipantRole(null);
                                        setParticipantDropdownRole(null);
                                    }}
                                >
                                    <IconUserPlus size={14} stroke={1.5} aria-hidden />
                                </button>
                            </PopupMenu.Trigger>
                            <PopupMenu.Content
                                size="sm"
                                menu={addableParticipantRoles.map((role) => ({
                                    key: role.value,
                                    label: role.label,
                                    onClick: () => {
                                        void handleAddParticipantRole(role.value);
                                    },
                                }))}
                                classNames={{
                                    content: 'z-[1600] min-w-[128px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-1 shadow-[0_4px_14px_rgba(0,0,0,0.08)]',
                                    item: 'flex w-full items-center rounded-[6px] px-2 py-1.5 text-left text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-cmpt-input,#f5f6f7)]',
                                }}
                            />
                        </PopupMenu>
                        </span></Tooltip>
                    </div>
                ) : null}

            </SidebarGroup>
            <RequirementConfirmDialogV5
                open={pendingDeleteRoleKey !== null}
                onOpenChange={(open) => {
                    if (!open && !patchReq.isPending) setPendingDeleteRoleKey(null);
                }}
                title="确认删除角色"
                description={`删除后将移除 ${pendingDeleteRoleKey ? (roleLinkedNodeCounts?.[pendingDeleteRoleKey] ?? 0) : 0} 个关联流程节点，此操作不可撤销，是否继续？`}
                confirmText="继续删除"
                cancelText="取消"
                loading={patchReq.isPending}
                onConfirm={() => void handleConfirmDeleteParticipantRole()}
                zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
            />
        </div>
    );
}

function RequirementActivityPanelV5({
    reqId,
    composerContainer,
    initialCommentId,
    initialParentCommentId,
}: {
    reqId: string;
    composerContainer?: HTMLElement | null;
    initialCommentId?: string;
    initialParentCommentId?: string;
}) {
    return (

        <ActivityTimelinePanel
            composerContainer={composerContainer}
            dockComposer
            embedded
            emptyVariant="compact"
            objectId={reqId}
            objectType="requirement"
            initialCommentId={initialCommentId}
            initialParentCommentId={initialParentCommentId}
        />
    );
}



export interface BoardPageProps {
    requirementId?: string;
    embeddedPreview?: boolean;
    previewOpen?: boolean;
    onClosePreview?: () => void;
    acceptanceCloseGuardRef?: React.Ref<AcceptanceCloseGuard>;
    returnInitialWorkItemToList?: boolean;
    onExitInitialWorkItemPreview?: () => void;
    onBackInitialWorkItemToRequirement?: () => void;
    onCopiedRequirementCreated?: (createdRequirement: Requirement) => void;
    onOpenRequirementPreview?: (requirementId: string, returnCardId?: string) => void;
    initialParticipantRole?: string;
    initialSelectedCardId?: string;
    /** 在需求任务列表定位并调用原完成确认，不进入任务执行视图。 */
    initialCompleteWorkItemId?: string;
    initialWorkItemId?: string;
    initialCommentId?: string;
    initialParentCommentId?: string;
    /** 抽屉预览是否处于全屏态，由外层 RequirementDetailPreviewDrawer 维护 */
    fullscreen?: boolean;
    onToggleFullscreen?: () => void;
}

export function BoardPageV5({
    requirementId,
    embeddedPreview = false,
    previewOpen = true,
    onClosePreview,
    acceptanceCloseGuardRef,
    returnInitialWorkItemToList,
    onExitInitialWorkItemPreview,
    onBackInitialWorkItemToRequirement,
    onCopiedRequirementCreated,
    onOpenRequirementPreview,
    initialParticipantRole,
    initialSelectedCardId,
    initialCompleteWorkItemId,
    initialWorkItemId,
    initialCommentId,
    initialParentCommentId,
    fullscreen = false,
    onToggleFullscreen,
}: BoardPageProps = {}) {
    // 只有外层真正接管了全屏（抽屉态）才显示收起图标；否则按钮维持「跳转整页」的旧语义
    const fullscreenExpanded = Boolean(onToggleFullscreen) && fullscreen;
    const navigate = useNavigate();
    const location = useLocation();
    const [searchParams, setSearchParams] = useSearchParams();
    const translationPreviewEnabled = import.meta.env.DEV && searchParams.get('translationPreview') === '1';
    const { id } = useParams();
    const activeRequirementId = requirementId ?? id;
    const listRoleTarget = location.state?.requirementListRoleTarget;
    const participantNavigationRole = initialParticipantRole ?? (listRoleTarget?.requirementId === activeRequirementId
        && ['PM', 'PD', 'DEV', 'QC', 'UI', 'actual_proposer', 'requirement_creator'].includes(listRoleTarget.role) ? listRoleTarget.role as string : undefined);
    const blockRequirementRead = useBlockRequirementRead(activeRequirementId);
    const openWorkflowEntry = useWorkflowEntry(`${activeRequirementId ?? ''}:${location.key}`, previewOpen);
    const { data: req, refetch, isLoading, isFetching: isRequirementFetching, error: requirementLoadError } = useRequirementQuery(activeRequirementId);
    const regional = Boolean(req?.regionalFlow);
    useAnalyticsView(REQUIREMENT_EVENTS.DETAIL_OPEN, req?.id, { requirement_id: req?.id, space_id: req?.spaceId, project_id: req?.projectId });
    // REQ-3774 C：页面停着不动时也能看到别人（或 Agent 经 MCP）的写入。
    // SSE 是主通道，断线时自动退回版本探针；两者都只触发 invalidate，不带业务数据。
    useRealtime(
        activeRequirementId ? [{ type: 'requirement' as const, id: activeRequirementId }] : [],
        { probeRequirementId: activeRequirementId ?? undefined, enabled: Boolean(activeRequirementId) && !blockRequirementRead },
    );
    useDocumentTitle(embeddedPreview ? null : req?.title);
    const requirementDelete = useRequirementDeleteAction(req, () => {
        if (onClosePreview) {
            onClosePreview();
        } else {
            const params = new URLSearchParams();
            if (req?.spaceId) params.set('spaceId', req.spaceId);
            const suffix = params.size ? `?${params.toString()}` : '';
            navigate(`/project-space/requirements${suffix}`, { replace: true });
        }
    }, REQUIREMENT_DETAIL_MODAL_Z_INDEX);
    const patchReq = usePatchRequirementMutation(activeRequirementId ?? '');
    // 描述乐观保存的失败在描述区右上角统一提示，不重复弹全局 toast。
    const patchDescription = usePatchRequirementMutation(activeRequirementId ?? '', { skipErrorToast: true });
    const terminateReq = useTerminateRequirementMutation(activeRequirementId ?? '');
    const terminateAndCreateReq = useTerminateAndCreateRequirementMutation(activeRequirementId ?? '');
    const startReq = useStartRequirementMutation(activeRequirementId ?? '');
    const patchCard = usePatchCardMutation(activeRequirementId ?? '');
    const completeCard = useCompleteCardMutation(activeRequirementId ?? '');
    const { data: flowRolesCatalog = [] } = useRolesQuery();
    const requirementTemplateId = normalizeUserId(req?.templateId);
    const { data: requirementTemplateDetail } = useTemplateDetailQuery(requirementTemplateId || null);
    const requirementWorkItemsQuery = useWorkItemsQuery(
        {
            requirementId: activeRequirementId,
            workItemType: 'requirement',
            sortBy: regional ? 'planned_start_at' : 'created_at',
            sortOrder: 'asc',
            limit: 500,
        },
        Boolean(activeRequirementId && req),
    );
    const reviewWorkItemsQuery = useWorkItemsQuery(
        {
            requirementId: activeRequirementId,
            workItemType: 'review',
            sortBy: regional ? 'planned_start_at' : 'created_at',
            sortOrder: 'asc',
            limit: 100,
        },
        Boolean(activeRequirementId && req),
        {
            skipErrorToast: true,
            // 质量审查由后端异步收口。流程页停留期间持续刷新执行中的
            // 审查任务，完成后 useWorkItemsQuery 会自动停止轮询，避免必须
            // 先进入审查详情才能让顶部流程节点更新样式。
            pollWhileInProgress: true,
        },
    );
    const hasSettlingReviewWorkItem = useMemo(() => {
        const completedRequirementWorkItemIds = new Set(
            (requirementWorkItemsQuery.data?.items ?? [])
                .filter((item) => item.status === 'completed' || item.status === 'done')
                .map((item) => item.id),
        );
        return (reviewWorkItemsQuery.data?.items ?? []).some((item) => (
            item.status !== 'completed'
            && item.status !== 'done'
            && Boolean(item.sourceWorkItemId)
            && completedRequirementWorkItemIds.has(item.sourceWorkItemId ?? '')
        ));
    }, [requirementWorkItemsQuery.data?.items, reviewWorkItemsQuery.data?.items]);

    useEffect(() => {
        if (!hasSettlingReviewWorkItem) return undefined;
        void reviewWorkItemsQuery.refetch();
        const timer = window.setInterval(() => {
            void reviewWorkItemsQuery.refetch();
        }, 3_000);
        return () => window.clearInterval(timer);
    }, [hasSettlingReviewWorkItem, reviewWorkItemsQuery.refetch]);

    const rollbackCard = useRollbackCardMutation(activeRequirementId ?? '');
    const currentUser = useCurrentUserStore((s) => s.user);
    const { data: spacesForPermission } = useSpacesQuery({ page: 1, pageSize: 100 });
    const requirementSpaceId = req?.spaceId ?? searchParams.get('spaceId') ?? undefined;
    const { data: sidebarBusinessesData, isLoading: isSidebarBusinessesLoading } = useBusinessTreeQuery(requirementSpaceId);
    const sidebarBusinessOptions = useMemo(
        () => getEditableBusinessTreeCascaderOptions(sidebarBusinessesData?.list ?? []),
        [sidebarBusinessesData?.list],
    );
    const canDeleteAnyTask = currentUser?.is_super_admin === true
        || spacesForPermission?.list.some((space) => space.id === requirementSpaceId && space.is_space_admin === true) === true;

    const [activityComposerDock, setActivityComposerDock] = useState<HTMLDivElement | null>(null);
    const [mapDetailCard, setMapDetailCard] = useState<any | null>(null);
    const [defaultSelectionSettled, setDefaultSelectionSettled] = useState(false);
    const openRequirementPreview = useCallback((requirementId: string) => {
        onOpenRequirementPreview?.(requirementId, mapDetailCard?.id);
    }, [mapDetailCard?.id, onOpenRequirementPreview]);
    const [agentFocusedNodeId, setAgentFocusedNodeId] = useState<string | null>(null);
    const [rollbackTargetCard, setRollbackTargetCard] = useState<any | null>(null);
    const [rollbackModalOpen, setRollbackModalOpen] = useState(false);
    const [titleEditing, setTitleEditing] = useState(false);
    const [terminateCreateOpen, setTerminateCreateOpen] = useState(false);
    const [copyRequirementInitialValues, setCopyRequirementInitialValues] = useState<CreateRequirementInitialValues | null>(null);
    const [terminateConfirmOpen, setTerminateConfirmOpen] = useState(false);
    const [restartConfirmOpen, setRestartConfirmOpen] = useState(false);
    const [terminateReason, setTerminateReason] = useState('');
    const [membersDraftSnapshot, setMembersDraftSnapshot] = useState<RequirementMembersDraftSnapshot | null>(null);
    const participantSave = usePendingSave();
    useRequirementDetailEditReset(() => setTitleEditing(false));
    useEffect(() => {
        if (req && isRequirementTerminated(req)) {
            setTitleEditing(false);
        }
    }, [req?.id, req?.status]);
    // T40 深链兜底：卡片/手敲深链常缺 spaceId 或带上用户当前空间（可能并非需求所属空间），
    // 需求加载完成后把 URL 自愈成需求所属空间，对齐 Bug 深链 /project-space/bugs/:id?spaceId=.. 形式。
    // 嵌入抽屉预览时不得改写宿主页面 URL。
    useEffect(() => {
        if (embeddedPreview) return;
        const healedSpaceId = resolveCanonicalRequirementSpaceId(
            req?.spaceId,
            searchParams.get('spaceId'),
            new Set((spacesForPermission?.list ?? []).map((space) => space.id)),
        );
        if (!healedSpaceId) return;
        const nextParams = new URLSearchParams(searchParams);
        nextParams.set('spaceId', healedSpaceId);
        setSearchParams(nextParams, { replace: true });
    }, [embeddedPreview, req?.spaceId, searchParams, setSearchParams, spacesForPermission]);
    const agentDetailSectionsRef = useRef<HTMLDivElement>(null);
    const setBoardMindmapShellFlush = useAppStore((s) => s.setBoardMindmapShellFlush);
    const setLastBoardPath = useOnboardingStore((s) => s.setLastBoardPath);
    const autoActivated = useRef(false);
    const typeSwitchSelectionTitleRef = useRef('');
    const workbenchOpenedCardRef = useRef('');
    const agentOpenedNodeRef = useRef('');
    const restoredCardSelectionRef = useRef('');
    const agentTaskPanelRef = useRef<HTMLDivElement>(null);
    const setAgentContextOverride = useAgentSessionStore((s) => s.setContextOverride);

    useEffect(() => {
        if (!req?.id) return;

        setAgentContextOverride({
            context: {
                page_type: 'requirement_detail',
                page_context_id: req.id,
                entity: buildRequirementAgentEntity({
                    requirementId: req.id,
                    title: req.title,
                    updatedAt: req.updatedAt,
                    spaceId: requirementSpaceId,
                    currentUserRole: getCurrentUserRequirementRole(req, currentUser?.userId),
                    currentUserRoles: currentUser?.roles,
                    phases: req.phases,
                    members: getAgentRequirementMembers(req),
                    focusedNodeId: agentFocusedNodeId,
                }),
            },
            label: `需求 · ${req.title}`,
        });

        return () => {
            setAgentContextOverride(null);
        };
    }, [
        req,
        requirementSpaceId,
        currentUser?.userId,
        currentUser?.roles,
        agentFocusedNodeId,
        setAgentContextOverride,
    ]);
    const urlExecutionWorkItemId = embeddedPreview
        ? readRequirementExecutionWorkItemId(searchParams, activeRequirementId)
        : '';
    const [embeddedExecutionDismissed, setEmbeddedExecutionDismissed] = useState(false);

    // URL 深链再次带上 workItemId 时，重新进入执行视图
    useEffect(() => {
        if (urlExecutionWorkItemId) {
            setEmbeddedExecutionDismissed(false);
        }
    }, [urlExecutionWorkItemId]);

    const executionWorkItemId = embeddedPreview
        ? (
            urlExecutionWorkItemId
            || (!embeddedExecutionDismissed ? (initialWorkItemId?.trim() || '') : '')
        )
        : '';

    const previousExecutionId = useRef('');
    useEffect(() => {
        const previous = previousExecutionId.current;
        previousExecutionId.current = executionWorkItemId;
        if (!previous || executionWorkItemId) return;
        const restore = () => {
            const row = document.querySelector<HTMLElement>(`[data-task-work-item-id="${CSS.escape(previous)}"]`);
            if (!row) return false;
            row.focus({ preventScroll: true });
            return true;
        };
        if (restore()) return;
        const observer = new MutationObserver(() => { if (restore()) observer.disconnect(); });
        observer.observe(document.body, { childList: true, subtree: true });
        return () => observer.disconnect();
    }, [executionWorkItemId]);

    const executionWorkItemQuery = useQuery({
        queryKey: ['work-item', executionWorkItemId],
        queryFn: () => fetchWorkItem(executionWorkItemId),
        enabled: Boolean(embeddedPreview && executionWorkItemId),
    });
    useDetailArrival('requirement', previewOpen && !executionWorkItemId ? activeRequirementId : undefined, Boolean(req && req.id === activeRequirementId), requirementLoadError);
    useDetailArrival('task', previewOpen && embeddedPreview ? executionWorkItemId : undefined, Boolean(req && executionWorkItemQuery.data), executionWorkItemQuery.error ?? requirementLoadError);

    useLayoutEffect(() => {
        setMapDetailCard(null);
        setDefaultSelectionSettled(false);
        setAgentFocusedNodeId(null);
        setRollbackTargetCard(null);
        setRollbackModalOpen(false);
        setMembersDraftSnapshot(null);
        autoActivated.current = false;
        restoredCardSelectionRef.current = '';
        setEmbeddedExecutionDismissed(false);
    }, [activeRequirementId]);

    // 进入看板时记录路径，供新手引导「看懂工作流」跳转使用
    useEffect(() => {
        if (embeddedPreview) return;
        const path = location.pathname + location.search;
        setLastBoardPath(path);
    }, [embeddedPreview, location.pathname, location.search, setLastBoardPath]);

    useEffect(() => {
        if (embeddedPreview) return;
        setBoardMindmapShellFlush(true);
        return () => setBoardMindmapShellFlush(false);
    }, [embeddedPreview, setBoardMindmapShellFlush]);

    useNarrowViewportSidebarCollapse(!embeddedPreview);

    const phases = useMemo(() => {
        const map = new Map<string, { title: string; cards: (WorkflowCardState & { id: string })[], phaseOrder: number }>();
        const templateDefs = buildTemplateCardDefinitions(requirementTemplateDetail);
        let defs: CardDefinition[] = templateDefs.length > 0
            ? templateDefs
            : [...((req as any)?.cardDefinitions || [])];

        // 兼容后端返回的数据结构
        if (req?.cards && (defs.length === 0 || req.developmentFlow?.skipped)) {
            const knownCards = new Set(defs.map((def) => def.id));
            Object.entries(req.cards).forEach(([id, cardData]) => {
                if (knownCards.has(id)) return;
                if (knownCards.size && !resolveSelectedRequirementNodeId(cardData as any)) return;
                if ('phaseName' in cardData && 'title' in cardData) {
                    const nodeId = resolveSelectedRequirementNodeId(cardData as any);
                    defs.push({
                        id,
                        series: (cardData as any).series || 'P',
                        title: (cardData as any).title,
                        phaseIndex: (cardData as any).phaseOrder || 0,
                        phaseTitle: (cardData as any).phaseName,
                        sortOrder: (cardData as any).sortOrder,
                        canSkip: (cardData as any).canSkip,
                        skipTaskGeneration: (cardData as any).skipTaskGeneration,
                        roleKey: (cardData as any).roleKey,
                        roles: (cardData as any).roles,
                        ...(nodeId ? { nodeId, requirementNodeId: nodeId } : {}),
                    } as CardDefinition);
                }
            });
        }
        defs = mergeWorkItemCardDefinitions(defs, requirementWorkItemsQuery.data?.items ?? []);

        // 如果后端返回了 phases 数组，优先使用它来建立阶段顺序映射
        const phaseOrderMap = new Map<string, number>();
        if (req?.phases && Array.isArray(req.phases)) {
            req.phases.forEach((p: any) => {
                if (p.phaseName) {
                    phaseOrderMap.set(p.phaseName, p.phaseOrder ?? 0);
                }
            });
        }

        for (const c of defs) {
            // 只展示后端有对应记录的卡片，避免模板新增节点后旧需求出现幽灵卡片
            const cardState = req?.cards?.[c.id] || (c.cardId ? req?.cards?.[c.cardId] : undefined) || (c.nodeCode ? req?.cards?.[c.nodeCode] : undefined);
            if (!cardState) continue;
            if (!map.has(c.phaseTitle)) {
                const order = phaseOrderMap.get(c.phaseTitle) ?? c.phaseIndex ?? 0;
                map.set(c.phaseTitle, { title: c.phaseTitle, cards: [], phaseOrder: order });
            }
            const nodeId = resolveSelectedRequirementNodeId(cardState as any) || resolveSelectedRequirementNodeId(c as any);
            map.get(c.phaseTitle)!.cards.push({
                ...c,
                ...cardState,
                id: c.id,
                ...(nodeId ? { nodeId, requirementNodeId: nodeId } : {}),
            } as any);
        }

        // 按照 phaseOrder 排序
        return Array.from(map.entries()).sort((a, b) => {
            return a[1].phaseOrder - b[1].phaseOrder;
        }).map(p => {
            // 对每个阶段内的卡片按照 sortOrder 排序
            p[1].cards.sort((c1, c2) => (c1.sortOrder ?? 0) - (c2.sortOrder ?? 0));
            return p;
        });
    }, [(req as any)?.cardDefinitions, req?.cards, req?.phases, req?.developmentFlow?.skipped, requirementTemplateDetail, requirementWorkItemsQuery.data?.items]);

    const activeRequirementRoleKeys = useMemo(
        () => {
            // 流程图节点显示以 enabledRoleKeys 为准（见 flowVisibility.buildRequirementActiveRoleKeys）。
            // 有本地 draft 时只覆盖 members/participants，enabledRoleKeys 始终与服务端取并集，
            // 避免编辑关注人后 draft 收缩把流程节点一起抹掉。
            const roleSource: {
                members?: Requirement['members'];
                participants?: RoleParticipants;
                enabledRoleKeys?: string[];
            } = {
                members: req?.members,
                participants: req?.participants,
                enabledRoleKeys: req?.enabledRoleKeys,
            };
            if (membersDraftSnapshot && req?.id && membersDraftSnapshot.requirementId === req.id) {
                roleSource.members = membersDraftSnapshot.members;
                roleSource.participants = membersDraftSnapshot.participants;
                roleSource.enabledRoleKeys = [...new Set([
                    ...(req?.enabledRoleKeys ?? []),
                    ...(membersDraftSnapshot.enabledRoleKeys ?? []),
                ])];
            }
            return buildRequirementActiveRoleKeys(roleSource, flowRolesCatalog);
        },
        [membersDraftSnapshot, req?.id, req?.members, req?.participants, req?.enabledRoleKeys, flowRolesCatalog],
    );

    const memberVisiblePhases = useMemo(() => phases
        .map(([name, ph]) => [
            name,
            {
                ...ph,
                cards: ph.cards.filter((card) => (
                    !isTranslationFlowCard(card)
                    && (regional || shouldShowRequirementFlowCard(card, activeRequirementRoleKeys, flowRolesCatalog))
                )),
            },
        ] as typeof phases[number])
        .filter(([, ph]) => ph.cards.length > 0), [phases, activeRequirementRoleKeys, flowRolesCatalog, regional]);

    const artifactProtectedRoleKeys = useMemo(() => (
        buildArtifactProtectedRequirementParticipantRoleKeys({
            cards: phases.flatMap(([, phase]) => phase.cards),
            workItems: requirementWorkItemsQuery.data?.items ?? [],
            resolveRoleKeys: (card) => getRequirementFlowCardRoleKeys(card, flowRolesCatalog),
        })
    ), [phases, requirementWorkItemsQuery.data?.items, flowRolesCatalog]);

    const roleLinkedNodeCounts = useMemo(() => (
        buildRequirementParticipantRoleNodeCounts({
            cards: phases.flatMap(([, phase]) => phase.cards),
            resolveRoleKeys: (card) => getRequirementFlowCardRoleKeys(card, flowRolesCatalog),
        })
    ), [phases, flowRolesCatalog]);

    const taskLinkedRoleKeys = useMemo(() => (
        buildTaskLinkedParticipantRoleKeys({
            cards: phases.flatMap(([, phase]) => phase.cards),
            resolveRoleKeys: (card) => getRequirementFlowCardRoleKeys(card, flowRolesCatalog),
        })
    ), [phases, flowRolesCatalog]);

    const currentActiveNodeTitle = useMemo(
        () => (req ? resolveRequirementActiveNodeTitle(req, memberVisiblePhases) : undefined),
        [memberVisiblePhases, req],
    );

    const skipableCards = useMemo(
        () => collectSkippableFlowCards(memberVisiblePhases, req?.cards),
        [memberVisiblePhases, req?.cards],
    );

    const hiddenDevelopmentCardIds = req?.developmentFlow?.hiddenCardIds ?? req?.developmentFlow?.skippedCardIds;
    const filteredPhases = useMemo(() => {
        const visible = filterSkippedFlowCards(memberVisiblePhases, req?.cards, hiddenDevelopmentCardIds);
        if (!regional) return visible;
        return visible.flatMap(([key, phase]) => phase.cards.map(card => [
            `${key}:${card.id}`, { ...phase, cards: [card] },
        ] as typeof visible[number]));
    }, [memberVisiblePhases, req?.cards, hiddenDevelopmentCardIds, regional]);
    const reviewAnchorNodeStatuses = useMemo(() => {
        const statuses: Record<string, string | undefined> = {};
        for (const [, phase] of filteredPhases) {
            for (const card of phase.cards) {
                const status = req?.cards?.[card.id]?.status
                    ?? (card.cardId ? req?.cards?.[card.cardId]?.status : undefined)
                    ?? (card.nodeCode ? req?.cards?.[card.nodeCode]?.status : undefined);
                for (const identity of [card.nodeCode, card.cardId, card.id]) {
                    const key = identity?.trim();
                    if (key) statuses[key] = status;
                }
            }
        }
        return statuses;
    }, [filteredPhases, req?.cards]);
    const reviewFlowNodes = useMemo(
        () => buildRequirementReviewFlowNodes(
            [
                ...(requirementWorkItemsQuery.data?.items ?? []),
                ...(reviewWorkItemsQuery.data?.items ?? []),
            ],
            reviewAnchorNodeStatuses,
        ),
        [
            requirementWorkItemsQuery.data?.items,
            reviewAnchorNodeStatuses,
            reviewWorkItemsQuery.data?.items,
        ],
    );
    const informationReviewFlowNode = useMemo(
        () => reviewFlowNodes.find((node) => node.reviewType === REQUIREMENT_INFO_REVIEW),
        [reviewFlowNodes],
    );
    const isCurrentUserRequirementPD = useMemo(
        () => {
            if (!req || !currentUser) return false;
            const currentUserIdentities = new Set([
                currentUser.userId,
                currentUser.user_key,
                currentUser.username,
            ].filter(Boolean));
            const isPDMember = (req.members ?? []).some((member) => (
                toDisplayRoleKey(member.roleKey) === 'PD'
                && member.users?.some((user) => (
                    currentUserIdentities.has(user.userId)
                    || currentUserIdentities.has(user.id ?? '')
                    || currentUserIdentities.has(user.userKey ?? '')
                    || currentUserIdentities.has(user.username ?? '')
                ))
            ));
            return isPDMember
                || (req.participants?.PD ?? []).some((identity) => currentUserIdentities.has(identity));
        },
        [currentUser, req],
    );
    const mindMapPhases = useMemo(() => {
        if (reviewFlowNodes.length === 0) return filteredPhases;
        return filteredPhases.flatMap(([phaseKey, phase]) => {
            const anchorCodes = new Set(phase.cards.flatMap((card) => [
                normalizeUserId(card.nodeCode),
                normalizeUserId(card.cardId),
                normalizeUserId(card.id),
            ]).filter(Boolean));
            const appendedReviewPhases = reviewFlowNodes
                .filter((node) => anchorCodes.has(node.anchorNodeCode))
                .map((node) => [
                    `review-flow:${node.reviewType}`,
                    {
                        title: node.title,
                        phaseOrder: phase.phaseOrder,
                        cards: [{
                            id: node.id,
                            cardId: node.id,
                            nodeCode: node.id,
                            title: node.title,
                            series: 'P',
                            status: node.status,
                            sortOrder: Number.MAX_SAFE_INTEGER,
                            isReview: true,
                            reviewType: node.reviewType,
                        }],
                    },
                ] as typeof filteredPhases[number]);
            return [[phaseKey, phase] as typeof filteredPhases[number], ...appendedReviewPhases];
        });
    }, [filteredPhases, reviewFlowNodes]);
    const mindMapCardStates = useMemo(() => {
        const states: Record<string, WorkflowCardState> = { ...(req?.cards ?? {}) };
        const active = req?.regionalCurrentNodeCode;
        if (active && states[active]) states[active] = { ...states[active], status: 'active' };
        for (const node of reviewFlowNodes) {
            states[node.id] = {
                id: node.id,
                cardId: node.id,
                nodeCode: node.id,
                title: node.title,
                series: 'P',
                status: node.status,
            };
        }
        return states;
    }, [req?.cards, req?.regionalCurrentNodeCode, reviewFlowNodes]);
    const scheduleCardStates = usePostCompletionTaskWarnings(
        activeRequirementId, mindMapCardStates, requirementWorkItemsQuery.data?.items ?? [],
    );

    // 抽屉深链 / 去执行：按 workItem 聚焦对应流程节点。
    // review work item 必须恢复到虚拟审查节点，不能使用它关联的普通父节点 nodeCode。
    useEffect(() => {
        if (!embeddedPreview || !req || !executionWorkItemId) return;
        const targetWorkItem = executionWorkItemQuery.data
            ?? requirementWorkItemsQuery.data?.items?.find((item) => item.id === executionWorkItemId)
            ?? reviewWorkItemsQuery.data?.items?.find((item) => item.id === executionWorkItemId);
        if (!targetWorkItem) return;
        const targetCardId = resolveWorkItemFlowNodeId(targetWorkItem);
        if (!targetCardId) return;
        const targetCard = mindMapPhases
            .flatMap(([, phase]) => phase.cards)
            .find((card) => (
                card.id === targetCardId
                || card.cardId === targetCardId
                || normalizeUserId(card.nodeCode) === targetCardId
                || normalizeUserId(card.requirementNodeId) === targetCardId
            ));
        if (!targetCard) return;
        setMapDetailCard(targetCard);
        setAgentFocusedNodeId(
            targetCard.isReview
                ? null
                : resolveSelectedRequirementNodeId(targetCard) || targetCard.id,
        );
    }, [
        embeddedPreview,
        executionWorkItemId,
        executionWorkItemQuery.data,
        mindMapPhases,
        req,
        requirementWorkItemsQuery.data?.items,
        reviewWorkItemsQuery.data?.items,
    ]);

    useEffect(() => {
        if (!mapDetailCard) return;
        if (!mapDetailCard.isReview) {
            const title = mapDetailCard.title?.trim();
            if (title) typeSwitchSelectionTitleRef.current = title;
            return;
        }
        const review = reviewFlowNodes.find((node) => node.id === mapDetailCard.id);
        if (!review) return;
        const anchor = mindMapPhases
            .flatMap(([, phase]) => phase.cards)
            .find((card) => !card.isReview && (
                card.nodeCode === review.anchorNodeCode
                || card.cardId === review.anchorNodeCode
                || card.id === review.anchorNodeCode
            ));
        const title = anchor?.title?.trim();
        if (title) typeSwitchSelectionTitleRef.current = title;
    }, [mapDetailCard, mindMapPhases, reviewFlowNodes]);

    useEffect(() => {
        if (!mapDetailCard) return;
        const stillVisible = mindMapPhases.some(([, phase]) => phase.cards.some((card) => card.id === mapDetailCard.id));
        if (stillVisible) return;
        const cards = mindMapPhases.flatMap(([, phase]) => phase.cards);
        const sourceTitle = mapDetailCard.isReview ? typeSwitchSelectionTitleRef.current : mapDetailCard.title;
        const nextCard = findTypeSwitchSelectionCard(cards, sourceTitle);
        if (searchParams.get('cardId') === mapDetailCard.id) {
            const nextParams = new URLSearchParams(searchParams);
            nextParams.delete('cardId');
            setSearchParams(nextParams, { replace: true });
        }
        if (nextCard) {
            autoActivated.current = true;
            setMapDetailCard(nextCard);
            setAgentFocusedNodeId(
                nextCard.isReview ? null : resolveSelectedRequirementNodeId(nextCard) || nextCard.id,
            );
            return;
        }
        setMapDetailCard(null);
        // 标题表没有对应节点时，让 auto-activate 重新定位。
        autoActivated.current = false;
    }, [mapDetailCard, mindMapPhases, searchParams, setSearchParams]);

    // 后端在切换需求类型、节点状态流转时会刷新 currentVisibleNodeCode；
    // 当前未选中任何卡片且后端给出当前节点时，优先按后端位置选中，
    // 避免 auto-activate 兜底跳到「第一个未完成」节点而非回退目标节点。
    useEffect(() => {
        if (regional || mapDetailCard || autoActivated.current) return;
        const code = req?.currentVisibleNodeCode?.trim();
        if (!code) return;
        const target = mindMapPhases
            .flatMap(([, phase]) => phase.cards)
            .find((card) => card.id === code || card.nodeCode === code || card.cardId === code);
        if (!target) return;
        autoActivated.current = true;
        setMapDetailCard(target);
        setAgentFocusedNodeId(
            target.isReview ? null : resolveSelectedRequirementNodeId(target) || target.id,
        );
    }, [mapDetailCard, mindMapPhases, req?.currentVisibleNodeCode, regional]);

    useEffect(() => {
        if (!activeRequirementId || !initialSelectedCardId) return;
        const restoreKey = `${activeRequirementId}:${initialSelectedCardId}`;
        if (restoredCardSelectionRef.current === restoreKey) return;
        const restoredCard = mindMapPhases
            .flatMap(([, phase]) => phase.cards)
            .find((card) => (
                card.id === initialSelectedCardId
                || card.cardId === initialSelectedCardId
                || resolveSelectedRequirementNodeId(card) === initialSelectedCardId
            ));
        if (!restoredCard) return;
        restoredCardSelectionRef.current = restoreKey;
        autoActivated.current = true;
        setMapDetailCard(restoredCard);
        setAgentFocusedNodeId(
            restoredCard.isReview
                ? null
                : resolveSelectedRequirementNodeId(restoredCard) || restoredCard.id,
        );
    }, [activeRequirementId, initialSelectedCardId, mindMapPhases]);

    // Honor explicit focus before choosing the default node.
    useEffect(() => {
        if (autoActivated.current || !req) return;

        const focusCardId = searchParams.get('cardId');
        if (focusCardId) {
            const targetCard = mindMapPhases
                .flatMap(([, phase]) => phase.cards)
                .find((card) => card.id === focusCardId);
            if (targetCard) {
                autoActivated.current = true;
                setMapDetailCard(targetCard);
                setAgentFocusedNodeId(
                    targetCard.isReview
                        ? null
                        : resolveSelectedRequirementNodeId(targetCard) || targetCard.id,
                );
                return;
            }
            if (
                getRequirementReviewTypeForFlowNodeId(focusCardId)
                && reviewWorkItemsQuery.isLoading
            ) {
                return;
            }
        }

        if (regional) {
            if (mapDetailCard) return;
            const target = resolveRegionalScheduleDefaultNode(
                mindMapPhases.flatMap(([, phase]) => phase.cards),
                req,
            );
            setDefaultSelectionSettled(true);
            if (!target) return;
            autoActivated.current = true;
            setMapDetailCard(target);
            setAgentFocusedNodeId(resolveSelectedRequirementNodeId(target) || target.id);
            return;
        }

        if (!currentUser) return;
        if (reviewWorkItemsQuery.isLoading) return;

        if (
            informationReviewFlowNode
            && informationReviewFlowNode.status !== 'done'
            && isCurrentUserRequirementPD
        ) {
            const informationReviewCard = mindMapPhases
                .flatMap(([, phase]) => phase.cards)
                .find((card) => card.id === informationReviewFlowNode.id);
            if (informationReviewCard) {
                autoActivated.current = true;
                setMapDetailCard(informationReviewCard);
                setAgentFocusedNodeId(null);
                return;
            }
        }

        autoActivated.current = true;
        setDefaultSelectionSettled(true);

        const activeCards = memberVisiblePhases.flatMap(([, phase]) => phase.cards).filter((c) => {
            const st = req.cards[c.id]?.status ?? 'pending';
            return st !== 'done' && st !== 'skipped';
        });

        // Try to find the first card owned by the current user
        const userCard = activeCards.find((c) => {
            if (c.defaultTaskRules) {
                return matchesDefaultTaskRuleLocation({
                    rules: c.defaultTaskRules,
                    roleCatalog: flowRolesCatalog,
                    members: req.members,
                    participants: req.participants,
                    currentUser,
                });
            }

            // Primary: assigneeUserId or an explicit node participant supplied by backend
            const assigneeId = req.cards[c.id]?.assigneeUserId;
            if (assigneeId) return assigneeId === currentUser.userId
                || req.cards[c.id]?.participantUserIds?.includes(currentUser.userId) === true;

            const roleKeys = getRequirementFlowCardRoleKeys(c, flowRolesCatalog);
            return roleKeys.some((role) => (
                req.participants?.[role as keyof RoleParticipants] ?? []
            ).includes(currentUser.username));
        });

        // If no match, fall back to the first active card
        const target = userCard ?? activeCards[0] ?? null;
        if (target) {
            setMapDetailCard(target);
            setAgentFocusedNodeId(
                resolveSelectedRequirementNodeId(target) || target.id,
            );
        }
    }, [
        req,
        currentUser,
        memberVisiblePhases,
        mindMapPhases,
        mapDetailCard,
        searchParams,
        flowRolesCatalog,
        reviewWorkItemsQuery.isLoading,
        informationReviewFlowNode,
        isCurrentUserRequirementPD,
        regional,
    ]);

    useEffect(() => {
        if (!req || searchParams.get('fromWorkbench') !== '1') return;
        const focusCardId = searchParams.get('cardId');
        if (!focusCardId) return;
        const openKey = `${req.id}:${focusCardId}`;
        if (workbenchOpenedCardRef.current === openKey) return;
        const targetCard = phases.flatMap(([, phase]) => phase.cards).find((card) => card.id === focusCardId);
        if (!targetCard) return;
        workbenchOpenedCardRef.current = openKey;
        setMapDetailCard(targetCard);
        setAgentFocusedNodeId(
            resolveSelectedRequirementNodeId(targetCard) || targetCard.id,
        );
    }, [req, phases, searchParams]);

    const agentNodeCode = searchParams.get('agentNodeCode')?.trim() || '';
    const agentFallbackNodeCode =
        searchParams.get('agentFallbackNodeCode')?.trim() || '';
    const agentPromptCreate = searchParams.get('agentPromptCreate') === '1';
    const agentShowAllTasks = searchParams.get('agentShowAllTasks') === '1';
    const [agentShowAllTasksRequestKey, setAgentShowAllTasksRequestKey] =
        useState('');
    const agentTab = searchParams.get('agentTab')?.trim() || '';

    useEffect(() => {
        if (!agentShowAllTasks) return;
        setAgentShowAllTasksRequestKey(location.key);
        const nextSearchParams = new URLSearchParams(searchParams);
        nextSearchParams.delete('agentShowAllTasks');
        setSearchParams(nextSearchParams, { replace: true });
    }, [agentShowAllTasks, location.key, searchParams, setSearchParams]);

    useEffect(() => {
        if (!req || !agentNodeCode) return;
        const openKey = `${req.id}:${agentNodeCode}:${agentFallbackNodeCode}:${location.key}`;
        if (agentOpenedNodeRef.current === openKey) return;
        const cards = phases.flatMap(([, phase]) => phase.cards);
        const targetCard =
            findRequirementNodeByCode(cards, agentNodeCode) ??
            (agentFallbackNodeCode
                ? findRequirementNodeByCode(cards, agentFallbackNodeCode)
                : undefined);
        agentOpenedNodeRef.current = openKey;
        if (!targetCard) {
            const fallbackText = agentFallbackNodeCode
                ? ` 或回退节点 ${agentFallbackNodeCode}`
                : '';
            showNotification({ type: 'warning', message: `未找到节点 ${agentNodeCode}${fallbackText}` });
            return;
        }
        setMapDetailCard(targetCard);
        setAgentFocusedNodeId(
            resolveSelectedRequirementNodeId(targetCard) || targetCard.id,
        );
    }, [agentFallbackNodeCode, agentNodeCode, location.key, phases, req]);

    useEffect(() => {
        if (!agentNodeCode || !mapDetailCard) return;
        const selected =
            findRequirementNodeByCode([mapDetailCard], agentNodeCode) ??
            (agentFallbackNodeCode
                ? findRequirementNodeByCode(
                    [mapDetailCard],
                    agentFallbackNodeCode,
                )
                : undefined);
        if (!selected) return;
        const frame = window.requestAnimationFrame(() => {
            agentTaskPanelRef.current?.scrollIntoView({
                behavior: 'smooth',
                block: 'start',
            });
        });
        return () => window.cancelAnimationFrame(frame);
    }, [agentFallbackNodeCode, agentNodeCode, mapDetailCard]);

    useEffect(() => {
        if (!req || (agentTab !== 'bugs' && agentTab !== 'comment')) return;
        const frame = window.requestAnimationFrame(() => {
            agentDetailSectionsRef.current?.scrollIntoView({
                behavior: 'smooth',
                block: 'start',
            });
        });
        return () => window.cancelAnimationFrame(frame);
    }, [agentTab, location.key, req]);

    // Fetch rollback preview from backend (determines Case A/B in RollbackCardModal)
    const { data: rollbackPreview } = useRollbackPreviewQuery(
        activeRequirementId ?? '',
        rollbackTargetCard?.id ?? '',
        { enabled: rollbackModalOpen && Boolean(rollbackTargetCard) },
    );
    const rollbackDownstreamCards = (rollbackPreview?.affectedCards ?? []).map((c) => ({
        id: c.cardId,
        title: c.title,
        phaseName: c.phaseName,
    }));

    const handleRollback = async (reason: RollbackReason, reasonDetail: string) => {
        if (!rollbackTargetCard) return;
        try {
            await rollbackCard.mutateAsync({
                cardId: rollbackTargetCard.id,
                reason,
                reasonDetail,
            });
            showNotification({ type: 'success', message: '卡片已回滚至进行中' });
            setRollbackModalOpen(false);
            setRollbackTargetCard(null);
            void refetch();
        } catch (error) {
            showErrorToast(error, '回滚失败，请重试');
        }
    };

    const handleBack = () => {
        if (onClosePreview) {
            onClosePreview();
            return;
        }
        const returnTo = safeInternalReturnPath(searchParams.get('returnTo'));
        if (returnTo) {
            navigate(returnTo);
            return;
        }
        if (location.pathname.startsWith('/project-space/requirements/')) {
            const suffix = searchParams.toString() ? `?${searchParams.toString()}` : '';
            navigate(`/project-space/requirements${suffix}`);
            return;
        }

        if (searchParams.get('fromWorkbench') === '1') {
            navigate('/?restoreWorkbench=1');
            return;
        }

        // 新标签页或外部链接直接打开时没有应用内上一页，后退无效，回到所属空间的需求列表
        const historyIndex = window.history.state?.idx as number | undefined;
        if (typeof historyIndex === 'number' && historyIndex > 0) {
            navigate(-1);
            return;
        }
        const spaceId = searchParams.get('spaceId') || req?.spaceId;
        navigate(spaceId ? `/project-space/requirements?spaceId=${encodeURIComponent(spaceId)}` : '/project-space/requirements', { replace: true });
    };

    if (!req) {
        return <DetailLoadState entity="需求" loading={isLoading} error={requirementLoadError}
            retrying={isRequirementFetching} onRetry={() => { void refetch(); }}
            onClose={handleBack} headerHeight={40}
            fullscreen={fullscreenExpanded} onToggleFullscreen={onToggleFullscreen} />;
    }

    const frozen = isRequirementFrozen(req);
    const detailReadOnly = isRequirementTerminated(req) || req.status === 'suspended';

    const toggleSkip = async (cardId: string, nextSkip: boolean) => {
        if (frozen) return;
        try {
            await patchCard.mutateAsync({
                cardId,
                patch: { status: nextSkip ? 'skipped' : 'pending' },
            });
            if (nextSkip && mapDetailCard?.id === cardId) {
                setMapDetailCard(null);
            }
        } catch (error) {
            showErrorToast(error, '状态更新失败');
        }
    };

    const openTaskManagementCard = (cardId: string, workItemId?: string, options?: TaskEntryOptions) => {
        const target = mindMapPhases.flatMap(([, phase]) => phase.cards).find((card) => card.id === cardId);
        if (!target) {
            showNotification({ type: 'warning', message: '未找到对应流程节点' });
            return;
        }
        void openWorkflowEntry(workItemId, () => {
            setMapDetailCard(target);
            setAgentFocusedNodeId(
                target.isReview
                    ? null
                    : resolveSelectedRequirementNodeId(target) || target.id,
            );

            const normalizedWorkItemId = workItemId?.trim() || '';
            if (!normalizedWorkItemId) return;

            if (embeddedPreview) {
                const nextSearchParams = mergeRequirementDrawerShareSearchParams(searchParams, {
                    previewRequirementId: activeRequirementId || readOpenedRequirementId(searchParams),
                    workItemId: normalizedWorkItemId,
                });
                nextSearchParams.set(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM, normalizedWorkItemId);
                nextSearchParams.delete(ACCEPTANCE_DOCUMENT_VIEW_PARAM);
                nextSearchParams.set('cardId', target.id);
                if (options?.workflowCompletion) nextSearchParams.set(WORKFLOW_COMPLETION_TASK_PARAM, normalizedWorkItemId);
                else nextSearchParams.delete(WORKFLOW_COMPLETION_TASK_PARAM);
                setSearchParams(nextSearchParams, { replace: true });
                return;
            }

            if (!activeRequirementId) {
                showNotification({ type: 'warning', message: '缺少需求 ID，无法进入执行页' });
                return;
            }

            navigate(
                buildRequirementWorkItemExecutionPath(activeRequirementId, normalizedWorkItemId, {
                    searchParams: {
                        spaceId: requirementSpaceId,
                        cardId: target.id,
                        ...(options?.workflowCompletion ? { [WORKFLOW_COMPLETION_TASK_PARAM]: normalizedWorkItemId } : {}),
                    },
                    routeBase: location.pathname.startsWith('/board/') ? 'board' : 'project-space',
                }),
            );
        }, Boolean(target.isReview));
    };

    const leaveEmbeddedExecutionView = () => {
        setEmbeddedExecutionDismissed(true);
        if (!searchParams.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)) return;
        const nextSearchParams = new URLSearchParams(searchParams);
        nextSearchParams.delete(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM);
        nextSearchParams.delete(ACCEPTANCE_DOCUMENT_VIEW_PARAM);
        setSearchParams(nextSearchParams, { replace: true });
    };

    const backToRequirementDetail = () => {
        const normalizedInitialWorkItemId = initialWorkItemId?.trim() || '';
        const isInitialWorkbenchEntry = Boolean(
            onBackInitialWorkItemToRequirement
            && !embeddedExecutionDismissed
            && normalizedInitialWorkItemId
            && executionWorkItemId === normalizedInitialWorkItemId,
        );
        if (isInitialWorkbenchEntry) {
            setEmbeddedExecutionDismissed(true);
            onBackInitialWorkItemToRequirement?.();
            return;
        }
        leaveEmbeddedExecutionView();
    };

    const closeExecutionView = () => {
        const normalizedInitialWorkItemId = initialWorkItemId?.trim() || '';
        if (onExitInitialWorkItemPreview
            && !embeddedExecutionDismissed
            && normalizedInitialWorkItemId
            && executionWorkItemId === normalizedInitialWorkItemId) {
            onExitInitialWorkItemPreview();
            return;
        }
        leaveEmbeddedExecutionView();
    };

    const handleInformationReviewConfirmed = () => {
        leaveEmbeddedExecutionView();
        const solutionDesignCard = findRequirementNodeByCode(
            mindMapPhases
                .flatMap(([, phase]) => phase.cards)
                .filter((card) => !card.isReview),
            'research_1',
        );
        setMapDetailCard(solutionDesignCard ?? null);
        setAgentFocusedNodeId(solutionDesignCard
            ? resolveSelectedRequirementNodeId(solutionDesignCard) || solutionDesignCard.id
            : null);
    };

    const resolveFlowCard = (cardId: string) => (
        memberVisiblePhases.flatMap(([, phase]) => phase.cards).find((card) => card.id === cardId)
    );

    const completeTaskManagementNode = async (cardId: string) => {
        const target = resolveFlowCard(cardId);
        if (!target) {
            showNotification({ type: 'warning', message: '未找到对应流程节点' });
            return;
        }
        try {
            await completeCard.mutateAsync({
                cardId,
                remark: '已在任务管理中确认完成节点',
            });
            showNotification({ type: 'success', message: '节点已完成' });
            void refetch();
        } catch (error) {
            showErrorToast(error, '节点完成失败，请重试');
        }
    };

    const rollbackTaskManagementNode = (cardId: string) => {
        const target = resolveFlowCard(cardId);
        if (!target) {
            showNotification({ type: 'warning', message: '未找到对应流程节点' });
            return;
        }
        setRollbackTargetCard(target);
        setRollbackModalOpen(true);
    };

    const terminate = () => {
        setTerminateConfirmOpen(true);
    };

    const handleConfirmTerminate = async () => {
        try {
            await terminateReq.mutateAsync();
            showNotification({ type: 'success', message: '已终止' });
            setTerminateConfirmOpen(false);
        } catch (error) {
            showErrorToast(error, '终止需求失败，请重试');
        }
    };

    const buildRequirementDetailPath = (requirement: Requirement) => {
        const detailSearchParams = new URLSearchParams(searchParams);
        if (location.pathname.startsWith('/project-space/requirements/')) {
            const detailSpaceId = requirement.spaceId ?? detailSearchParams.get('spaceId');
            if (detailSpaceId) {
                detailSearchParams.set('spaceId', detailSpaceId);
            }
            const suffix = detailSearchParams.toString() ? `?${detailSearchParams.toString()}` : '';
            return `/project-space/requirements/${requirement.id}${suffix}`;
        }

        const suffix = detailSearchParams.toString() ? `?${detailSearchParams.toString()}` : '';
        return `/board/${requirement.id}${suffix}`;
    };

    const renderHeaderActionMenuLabel = (label: string) => (
        <span className="flex h-10 w-[140px] items-center whitespace-nowrap text-[14px] font-medium leading-5 text-[var(--color-text-text-primary,var(--app-text,#070808))]">
            {label}
        </span>
    );

    const handleHeaderActionMenuClick = (key: string) => {
        if (key === 'copy') {
            setCopyRequirementInitialValues(buildRequirementCopyInitialValues(req));
            return;
        }
        if (key === 'restart') {
            setRestartConfirmOpen(true);
            return;
        }
        if (key === 'terminate') {
            terminate();
            return;
        }
        if (key === 'terminate-and-create') {
            setTerminateReason('');
            setTerminateCreateOpen(true);
        }
    };

    const copyRequirementMenuItem = {
        key: 'copy',
        label: renderHeaderActionMenuLabel('复制需求'),
        icon: <RequirementCopyIcon size={16} />,
        onClick: () => handleHeaderActionMenuClick('copy'),
    };

    const setRegionalSuspended = async (regionalSuspended: boolean) => {
        try {
            await patchReq.mutateAsync({ regionalSuspended });
        } catch (error) {
            showErrorToast(error, regionalSuspended ? '挂起需求失败' : '恢复需求失败');
        }
    };
    const headerActionMenuItems = req.status === 'terminated' && regional
        ? [copyRequirementMenuItem]
        : req.status === 'terminated'
        ? [
            copyRequirementMenuItem,
            {
                key: 'restart',
                label: renderHeaderActionMenuLabel('重启需求'),
                icon: <RequirementRestartIcon size={16} />,
                onClick: () => handleHeaderActionMenuClick('restart'),
            },
        ]
        : req.status === 'completed'
            ? [copyRequirementMenuItem]
            : [
                copyRequirementMenuItem,
                ...(regional ? [{
                    key: 'regional-suspend',
                    label: renderHeaderActionMenuLabel(req.status === 'suspended' ? '恢复需求' : '挂起需求'),
                    icon: <RequirementRestartIcon size={16} />,
                    onClick: () => { if (!patchReq.isPending) void setRegionalSuspended(req.status !== 'suspended'); },
                }] : []),
                {
                    key: 'terminate',
                    label: renderHeaderActionMenuLabel('终止需求'),
                    icon: <RequirementDeleteIcon size={16} />,
                    onClick: () => handleHeaderActionMenuClick('terminate'),
                },
                {
                    key: 'terminate-and-create',
                    label: renderHeaderActionMenuLabel(TERMINATE_AND_CREATE_REQUIREMENT_LABEL),
                    icon: <RequirementCopyLinkIcon size={16} />,
                    onClick: () => handleHeaderActionMenuClick('terminate-and-create'),
                },
            ];

    const handleTerminateAndCreate = async () => {
        if (regional) {
            try {
                await terminateReq.mutateAsync();
                setTerminateCreateOpen(false);
                const initial = buildRequirementCopyInitialValues(req);
                setCopyRequirementInitialValues({
                    ...initial,
                    relatedRequirements: [{ id: req.id, title: req.title, requirementNo: req.requirementNo }, ...(initial.relatedRequirements ?? [])],
                });
            } catch (error) {
                showErrorToast(error, '终止需求失败');
            }
            return;
        }
        const reason = terminateReason.trim();
        if (!reason) {
            showNotification({ type: 'error', message: '请填写终止原因' });
            return;
        }
        if (reason.length > 500) {
            showNotification({ type: 'error', message: '终止原因需在 500 字以内' });
            return;
        }
        try {
            const result = await terminateAndCreateReq.mutateAsync({ terminateReason: reason });
            showNotification({ type: 'success', message: '已终止并创建关联需求' });
            setTerminateCreateOpen(false);
            setTerminateReason('');
            navigate(buildRequirementDetailPath(result.newRequirement));
        } catch (error) {
            const msg = error instanceof Error ? error.message : '终止并创建关联需求失败';
            if (msg === 'terminate_reason_required') {
                showNotification({ type: 'error', message: '请填写终止原因' });
            } else if (msg === 'requirement_already_terminated') {
                showNotification({ type: 'error', message: '需求已终止' });
            } else {
                showErrorToast(error, '终止并创建关联需求失败');
            }
        }
    };

    const handleConfirmRestart = async () => {
        try {
            await startReq.mutateAsync();
            showNotification({ type: 'success', message: '需求已重启' });
            setRestartConfirmOpen(false);
        } catch (error) {
            showErrorToast(error, '重启需求失败，请重试');
        }
    };

    const requirementDetailHeaderContent = (
        <>
            <div className="flex h-8 min-w-0 flex-1 items-center justify-between gap-3">
                <div className="flex min-w-0 flex-1 items-center gap-2">
                    <DetailHeaderTitle key={activeRequirementId} title={req.title} label="需求名称" readOnly={detailReadOnly}
                        editing={titleEditing} onEditingChange={setTitleEditing} onEditStart={notifyRequirementDetailEditStart}
                        onSave={title => patchReq.mutateAsync({ title })} />
                    {req.requirementNo ? (
                        <DetailNumberCopy className="requirement-detail-number" key={activeRequirementId} value={req.requirementNo} label="需求编号" />
                    ) : null}
                </div>
                <div className="requirement-detail-toolbar detail-header-toolbar flex shrink-0 items-center gap-4">
                    <DetailHeaderActions
                propertiesToggle={<RequirementPropertiesToggle />}
                numberCopy={req.requirementNo ? { label: '复制需求编号', onClick: () => copyDetailNumber(req.requirementNo!) } : undefined}
                        overflowItems={[{ key: 'nimbus', label: '前往云枢应用管理', icon: <NimbusIcon size={14} />, onClick: openRequirementNimbusApplications }]}
                        beforeClose={<NimbusApplicationsLinkButton />}
                        copy={{ onClick: () => {
                            const url = `${window.location.origin}${buildRequirementDetailFullPagePath(req.id, {
                                searchParams: { spaceId: requirementSpaceId },
                            })}`;
                            void copyText(sourcedUrl(url, 'share')).then((ok) => showNotification(ok
                                ? { type: 'success', message: '链接已复制' }
                                : { type: 'error', message: '复制失败' }));
                        } }}
                        fullscreen={embeddedPreview && (onToggleFullscreen || onClosePreview) ? {
                            expanded: fullscreenExpanded,
                            onToggle: () => {
                                if (onToggleFullscreen) {
                                    onToggleFullscreen();
                                    return;
                                }
                                onClosePreview?.();
                                navigate(attachRequirementReturnTo(
                                    buildRequirementDetailFullPagePath(req.id, { searchParams: { spaceId: requirementSpaceId } }),
                                    `${location.pathname}${location.search}`,
                                ));
                            },
                        } : undefined}
                        more={{
                            items: [
                                ...headerActionMenuItems,
                                ...(requirementDelete.menuItem ? [{ ...requirementDelete.menuItem, label: renderHeaderActionMenuLabel('删除需求') }] : []),
                            ],
                            onOpenChange: (open) => { if (open) notifyRequirementDetailEditStart(); },
                            contentProps: { classNames: {
                                content: 'z-[1600] max-h-[calc(100dvh-96px)] w-52 min-w-52 overflow-y-auto rounded-[8px] border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-2 shadow-[0_8px_24px_rgba(15,23,42,0.10)]',
                                item: 'flex h-10 w-full shrink-0 cursor-pointer items-center gap-2 rounded-[6px] px-2 py-0 text-left text-[14px] font-medium leading-5 text-[var(--color-text-text-primary,var(--app-text,#070808))] transition-colors hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:opacity-40',
                                icon: 'flex size-[20px] shrink-0 items-center justify-center text-[var(--color-icon-icon-primary)]',
                                label: 'min-w-0 flex-1 truncate',
                            } },
                        }}
                        close={embeddedPreview && onClosePreview
                            ? { label: '关闭', onClick: onClosePreview }
                            : { label: '返回', onClick: handleBack }}
                    />
                </div>
            </div>
        </>
    );

    if (embeddedPreview && executionWorkItemId) {
        const returnToList = returnInitialWorkItemToList && !embeddedExecutionDismissed
            && executionWorkItemId === initialWorkItemId?.trim() ? closeExecutionView : undefined;
        const executionHeaderExtra = (
            <>
                <WorkItemDrawerActions
                    requirementNo={req.requirementNo}
                    fullscreen={fullscreenExpanded}
                    onClose={closeExecutionView}
                    onCopyLink={() => {
                        const url = `${window.location.origin}${buildRequirementWorkItemExecutionPath(req.id, executionWorkItemId, {
                            searchParams: { spaceId: requirementSpaceId },
                        })}`;
                        void copyText(sourcedUrl(url, 'share')).then((ok) => showNotification(ok
                            ? { type: 'success', message: '链接已复制' }
                            : { type: 'error', message: '复制失败' }));
                    }}
                    onToggleFullscreen={onToggleFullscreen ?? (() => {
                        onClosePreview?.();
                        navigate(attachRequirementReturnTo(
                            buildRequirementWorkItemExecutionPath(req.id, executionWorkItemId, {
                                searchParams: { spaceId: requirementSpaceId, cardId: searchParams.get('cardId') ?? mapDetailCard?.id },
                            }), `${location.pathname}${location.search}`,
                        ));
                    })}
                />
            </>
        );

        if (isAcceptanceWorkItem(executionWorkItemQuery.data, req)
            && (!isQuickOptimizationDirectCompletionWorkItem(executionWorkItemQuery.data, req) || (executionWorkItemQuery.data?.status === 'completed' && executionWorkItemQuery.data?.nodeTitle !== '测试验证') || searchParams.get(ACCEPTANCE_DOCUMENT_VIEW_PARAM) === '1')) {
            return (
                <AcceptanceReportView
                    closeGuardRef={acceptanceCloseGuardRef}
                    requirement={req}
                    workItem={executionWorkItemQuery.data}
                    loading={executionWorkItemQuery.isLoading}
                    error={executionWorkItemQuery.isError}
                    embeddedPreview={embeddedPreview}
                    documentView={searchParams.get(ACCEPTANCE_DOCUMENT_VIEW_PARAM) === '1'}
                    onRetry={() => void executionWorkItemQuery.refetch()}
                    onBack={backToRequirementDetail}
                    onReturnToList={returnToList}
                    fullscreen={fullscreenExpanded}
                    onCopyLink={() => {
                        const url = `${window.location.origin}${buildRequirementWorkItemExecutionPath(req.id, executionWorkItemId, {
                            searchParams: { spaceId: requirementSpaceId },
                        })}`;
                        void copyText(sourcedUrl(url, 'share')).then((ok) => showNotification(ok
                            ? { type: 'success', message: '链接已复制' }
                            : { type: 'error', message: '复制失败' }));
                    }}
                    onToggleFullscreen={onToggleFullscreen ?? (() => {
                        onClosePreview?.();
                        navigate(attachRequirementReturnTo(
                            buildRequirementWorkItemExecutionPath(req.id, executionWorkItemId, {
                                searchParams: { spaceId: requirementSpaceId, cardId: searchParams.get('cardId') ?? mapDetailCard?.id },
                            }), `${location.pathname}${location.search}`,
                        ));
                    })}
                />
            );
        }

        return (
            <WorkItemExecutionViewV5
                requirement={req}
                workItem={executionWorkItemQuery.data}
                workItemLoading={executionWorkItemQuery.isLoading}
                workItemError={executionWorkItemQuery.isError}
                onRetry={() => void executionWorkItemQuery.refetch()}
                embeddedPreview
                headerExtra={executionHeaderExtra}
                headerPrompt={executionWorkItemQuery.data ? <CopyPromptButton requirementId={req.id} requirement={req} workItem={executionWorkItemQuery.data} /> : null}
                initialCommentId={initialCommentId}
                initialParentCommentId={initialParentCommentId}
                onReturnToList={returnToList}
                onBackToRequirement={backToRequirementDetail}
                onOpenRelatedRequirement={openRequirementPreview}
                onInformationReviewConfirmed={handleInformationReviewConfirmed}
                onPatchRequirement={(patch) => {
                    if (isRequirementTerminated(req)) return;
                    patchReq.mutate(patch as Partial<Requirement>);
                }}
            />
        );
    }

    return (
        <div className="requirement-detail-page task-detail-return relative flex min-h-0 flex-1 flex-col">
            <RequirementDetailV5Layout
                composerDock={(
                    <div
                        ref={setActivityComposerDock}
                        className="detail-layout-composer shrink-0 px-10 pb-6 pt-4 empty:hidden"
                        data-activity-composer-dock
                    />
                )}
                header={(
                    <>
                        <div data-detail-header="" className="requirement-detail-header flex h-[60px] shrink-0 items-center px-8">
                            {requirementDetailHeaderContent}
                        </div>
                        <div className="h-px shrink-0 bg-[var(--color-line-divider-strong)]" aria-hidden />
                    </>
                )}
                flow={null}
                taskPanel={(
                    <div ref={agentTaskPanelRef}>
                        <TaskManagementPanelV5
                            selectionPending={!mapDetailCard && !defaultSelectionSettled}
                            initialCompleteWorkItemId={initialCompleteWorkItemId}
                            titleExtra={(
                                regional ? <RegionalFlowControls state={req.regionalFlow} saving={patchReq.isPending}
                                    onToggle={(control, enabled) => {
                                        void patchReq.mutateAsync({ regionalFlowChange: { control, enabled } })
                                            .catch(error => showErrorToast(error, '流程设置失败'));
                                    }} /> : <RequirementFlowSkipControls
                                    cards={skipableCards}
                                    developmentFlow={req.developmentFlow}
                                    disabled={frozen || patchCard.isPending || Boolean(req.developmentFlow && patchReq.isPending)}
                                    onToggle={toggleSkip}
                                    onToggleDevelopmentFlow={(skipDevelopmentFlow) => patchReq.mutate({ skipDevelopmentFlow })}
                                />
                            )}
                            flow={(showAll) => (
                                <div className="flex flex-col gap-4" data-node-id="1221:131134" data-tour="tour-phase-node-select">
                                    {regional && req.status === 'suspended' && (
                                        <div className="rounded-md bg-[var(--color-cmpt-button-soft)] px-3 py-2 text-[13px]" role="status">
                                            需求已挂起
                                            {currentActiveNodeTitle ? `，当前节点：「${currentActiveNodeTitle}」` : ''}
                                            <button type="button" className="ml-3 underline"
                                                disabled={patchReq.isPending} onClick={() => void setRegionalSuspended(false)}>恢复</button>
                                        </div>
                                    )}
                                    <div data-tour="tour-phase-flow-progress" className="min-w-0 overflow-hidden">
                                        <RequirementScheduleFlow
                                            phases={mindMapPhases}
                                            cardStates={scheduleCardStates}
                                            regionalStatus={regional ? req.status : undefined}
                                            onCardClick={(card) => {
                                                const targetNodeCode = normalizeUserId(card.nodeCode)
                                                    || normalizeUserId(card.cardId)
                                                    || normalizeUserId(card.id);
                                                if (shouldBlockPDReviewFlowTarget(
                                                    isCurrentUserRequirementPD,
                                                    informationReviewFlowNode?.status
                                                        ?? (reviewWorkItemsQuery.isLoading ? 'pending' : undefined),
                                                    {
                                                        nodeCode: targetNodeCode,
                                                        reviewType: card.reviewType,
                                                    },
                                                )) {
                                                    showNotification({
                                                        type: 'warning',
                                                        message: '请等待需求信息审查完成',
                                                    });
                                                    return;
                                                }
                                                setMapDetailCard(card);
                                                setAgentFocusedNodeId(
                                                    card.isReview
                                                        ? null
                                                        : resolveSelectedRequirementNodeId(card) || card.id,
                                                );
                                            }}
                                            selectedCardId={mapDetailCard?.id}
                                            showAll={showAll}
                                        />
                                    </div>
                                </div>
                            )}
                            req={req}
                            reqId={req.id}
                            flowNodes={mindMapPhases.flatMap(([, phase]) => phase.cards)}
                            requirementStatus={req.status}
                            selectedCardId={mapDetailCard?.id}
                            selectedNodeId={mapDetailCard && !mapDetailCard.isReview
                                ? resolveSelectedRequirementNodeId(mapDetailCard)
                                : undefined}
                            selectedReviewType={mapDetailCard?.isReview ? mapDetailCard.reviewType : undefined}
                            compact={embeddedPreview}
                            canDeleteAnyTask={canDeleteAnyTask}
                            openAllTasksRequestKey={agentShowAllTasksRequestKey}
                            promptCreateForCurrentUser={Boolean(
                                agentPromptCreate &&
                                mapDetailCard &&
                                (findRequirementNodeByCode(
                                    [mapDetailCard],
                                    agentNodeCode,
                                ) ||
                                    (agentFallbackNodeCode &&
                                        findRequirementNodeByCode(
                                            [mapDetailCard],
                                            agentFallbackNodeCode,
                                        ))),
                            )}
                            onOpenCard={openTaskManagementCard}
                            onCompleteNode={completeTaskManagementNode}
                            onRollbackNode={rollbackTaskManagementNode}
                            onOpenRequirement={openRequirementPreview}
                        />
                    </div>
                )}
                details={(
                    <div ref={agentDetailSectionsRef} className="flex flex-col gap-6">
                        <RequirementDescriptionPanelV5
                            req={req}
                            onPatch={(patch) => {
                                if (isRequirementTerminated(req)) return Promise.reject(new Error('当前需求不可编辑'));
                                return patchDescription.mutateAsync(patch as Partial<Requirement>);
                            }}
                        />
                        {req.requiresTranslation === true || translationPreviewEnabled ? (
                            <RequirementTranslationErrorBoundary
                                resetKey={`${req.id}:${translationPreviewEnabled ? 'preview' : 'live'}`}
                            >
                                <RequirementTranslationPanelV5
                                    req={req}
                                    embeddedPreview={embeddedPreview}
                                    previewMode={translationPreviewEnabled}
                                />
                            </RequirementTranslationErrorBoundary>
                        ) : null}
                        <RequirementDocumentsPanelV5
                            reqId={req.id}
                            enabled
                            embeddedPreview={embeddedPreview}
                            readOnly={isRequirementFrozen(req)}
                            onOpenAcceptanceReport={(workItemId) => {
                                const normalizedWorkItemId = workItemId.trim();
                                if (!normalizedWorkItemId) return;
                                if (embeddedPreview) {
                                    const nextSearchParams = mergeRequirementDrawerShareSearchParams(searchParams, {
                                        previewRequirementId: activeRequirementId || readOpenedRequirementId(searchParams),
                                        workItemId: normalizedWorkItemId,
                                    });
                                    nextSearchParams.set(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM, normalizedWorkItemId);
                                    nextSearchParams.set(ACCEPTANCE_DOCUMENT_VIEW_PARAM, '1');
                                    setSearchParams(nextSearchParams, { replace: true });
                                    return;
                                }
                                navigate(buildRequirementWorkItemExecutionPath(req.id, normalizedWorkItemId, {
                                    searchParams: {
                                        spaceId: requirementSpaceId,
                                        cardId: searchParams.get('cardId'),
                                        [ACCEPTANCE_DOCUMENT_VIEW_PARAM]: '1',
                                    },
                                    routeBase: location.pathname.startsWith('/board/') ? 'board' : 'project-space',
                                }));
                            }}
                        />
                        <RequirementBugPanelV5 req={req} enabled embeddedPreview={embeddedPreview} />

                        <RequirementActivityPanelV5 composerContainer={activityComposerDock} reqId={req.id} initialCommentId={initialCommentId} initialParentCommentId={initialParentCommentId} />
                    </div>
                )}
                sidebar={(
                    // 左右内边距由 RequirementDetailV5Layout 的 aside 和 detailLayout.css 统一提供，这里不再补
                    <div className="flex flex-col gap-6">
                        <RequirementRoleFocusTarget roleKey={['actual_proposer', 'requirement_creator'].includes(participantNavigationRole ?? '') ? participantNavigationRole : undefined} requirementId={req.id}>
                        <RequirementDetailSidebarV5
                            requirement={req}
                            businessOptions={sidebarBusinessOptions}
                            businessLoading={isSidebarBusinessesLoading}
                            currentNodeTitle={currentActiveNodeTitle}
                            phases={memberVisiblePhases}
                            saving={patchReq.isPending}
                            modalZIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
                            onPatch={(patch) => {
                                if (isRequirementTerminated(req)) return Promise.reject(new Error('当前需求不可编辑'));
                                return patchReq.mutateAsync(patch);
                            }}
                        />
                        </RequirementRoleFocusTarget>
                        <RequirementRoleFocusTarget roleKey={['actual_proposer', 'requirement_creator'].includes(participantNavigationRole ?? '') ? undefined : participantNavigationRole} requirementId={req.id}>
                            <RequirementMembersTab
                                key={req.id}
                                req={req}
                                patchReq={patchReq}
                                onDraftChange={setMembersDraftSnapshot}
                                artifactProtectedRoleKeys={artifactProtectedRoleKeys}
                                roleLinkedNodeCounts={roleLinkedNodeCounts}
                                taskLinkedRoleKeys={taskLinkedRoleKeys}
                                onParticipantSave={participantSave.track}
                            />
                        </RequirementRoleFocusTarget>
                        <RequirementSecurityAcceptanceSidebarSection
                            requirement={req}
                            saving={patchReq.isPending}
                            onPatch={(patch) => {
                                if (isRequirementTerminated(req)) return Promise.reject(new Error('当前需求不可编辑'));
                                return patchReq.mutateAsync(patch);
                            }}
                        />
                        <CollabChatField beforeMutate={participantSave.wait} objectId={req.id} objectType="requirement" />
                    </div>
                )}
            />

        {copyRequirementInitialValues ? (
            <RightDrawer
                open
                onOpenChange={(open) => {
                    if (!open) setCopyRequirementInitialValues(null);
                }}
                width="min(1248px, calc(100vw - 48px))"
                zIndex={1100}
                closeOnClickOutside={false}
            >
                {({ close }) => (
                    <CreateRequirementPage
                        embedded
                        spaceId={copyRequirementInitialValues.spaceId}
                        initialValues={copyRequirementInitialValues}
                        navigateAfterCreated={!embeddedPreview}
                        onCancel={close}
                        onCreated={(createdRequirement) => {
                            setCopyRequirementInitialValues(null);
                            onCopiedRequirementCreated?.(createdRequirement);
                        }}
                    />
                )}
            </RightDrawer>
        ) : null}

        {requirementDelete.dialog}
        <RequirementConfirmDialogV5
            open={terminateConfirmOpen}
            onOpenChange={(open) => {
                if (!open && !terminateReq.isPending) setTerminateConfirmOpen(false);
            }}
            title="确定终止需求"
            description="确定要终止此需求吗？终止后不可恢复"
            confirmText="终止"
            cancelText="取消"
            loading={terminateReq.isPending}
            onConfirm={() => void handleConfirmTerminate()}
            zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
        />

        <RequirementConfirmDialogV5
            open={restartConfirmOpen}
            onOpenChange={(open) => {
                if (!open && !startReq.isPending) setRestartConfirmOpen(false);
            }}
            title="确定重启需求"
            description="重启后需求将恢复为进行中状态"
            confirmText="重启"
            cancelText="取消"
            loading={startReq.isPending}
            onConfirm={() => void handleConfirmRestart()}
            zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
        />

        {regional && <RequirementConfirmDialogV5
            open={terminateCreateOpen}
            onOpenChange={(open) => { if (!open && !terminateReq.isPending) setTerminateCreateOpen(false); }}
            title="确定终止并创建关联需求"
            description="确定要终止此需求吗？终止后不可恢复。"
            confirmText="终止并创建"
            loading={terminateReq.isPending}
            onConfirm={() => void handleTerminateAndCreate()}
            zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
        />}
        <GateModal
            opened={terminateCreateOpen && !regional}
            onClose={() => {
                if (terminateAndCreateReq.isPending) return;
                setTerminateCreateOpen(false);
            }}
            title={TERMINATE_AND_CREATE_REQUIREMENT_LABEL}
            type="lg"
            withCloseButton
            zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
            closeOnClickOutside={false}
            closeOnEscape={!terminateAndCreateReq.isPending}
            style={{ '--gui-modal-size': '588px' } as CSSProperties}
            classNames={{
                content: '!rounded-2xl !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))]',
                header: '!items-start !gap-4 !rounded-t-2xl !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-8 !pb-0 !pt-8',
                title: '!m-0 !text-[20px] !font-semibold !leading-7 !text-[var(--color-text-text-primary,var(--app-text))]',
                body: '!px-8 !pb-0 !pt-6',
            }}
            styles={{
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                content: { flex: '0 1 588px', width: 588, maxWidth: 'calc(100vw - 48px)' },
            }}
        >
            <div className="flex max-h-[min(620px,calc(100vh-220px))] flex-col overflow-y-auto overflow-x-hidden pr-1">
                <GateAlert type="warning" title="此操作不可撤销">
                    原需求将标记为“已终止”，新需求自动带入基本信息。
                </GateAlert>
                <label className="mt-8 block">
                    <span className="mb-1 block text-[14px] font-normal leading-[22px] text-[var(--color-text-text-primary,var(--app-text))]">
                        <span className="text-[var(--color-function-red,#f04438)]">*</span> 终止原因
                    </span>
                    <GateTextarea
                        rows={5}
                        maxLength={500}
                        resize="none"
                        showLimitText
                        value={terminateReason}
                        placeholder="请填写终止原因"
                        className="w-full"
                        onChange={(event) => setTerminateReason(event.currentTarget.value)}
                    />
                </label>
                <p className="m-0 mt-1 text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    新需求将自动带入旧需求基本信息
                </p>
            </div>
            <GateModal.Footer className="!flex !justify-end !gap-4 !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-8 !pb-8 !pt-8">
                <GateButton
                    type="secondary"
                    size="md"
                    h={40}
                    radius={99}
                    className="!px-5"
                    disabled={terminateAndCreateReq.isPending}
                    onClick={() => setTerminateCreateOpen(false)}
                >
                    取消
                </GateButton>
                <GateButton
                    type="primary"
                    size="md"
                    h={40}
                    radius={99}
                    className="!px-5"
                    loading={terminateAndCreateReq.isPending}
                    onClick={() => void handleTerminateAndCreate()}
                >
                    {TERMINATE_AND_CREATE_REQUIREMENT_CONFIRM_LABEL}
                </GateButton>
            </GateModal.Footer>
        </GateModal>

        {/* Rollback modal */}
        {rollbackTargetCard && (
            <RollbackCardModal
                open={rollbackModalOpen}
                cardTitle={rollbackTargetCard.title ?? ''}
                downstreamDoneCards={rollbackDownstreamCards}
                submitting={rollbackCard.isPending}
                onConfirm={(reason, reasonDetail) => void handleRollback(reason, reasonDetail)}
                onCancel={() => { setRollbackModalOpen(false); setRollbackTargetCard(null); }}
            />
        )}
        </div>
    );
}

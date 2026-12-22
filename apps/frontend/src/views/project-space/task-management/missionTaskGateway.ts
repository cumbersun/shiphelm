import { createMission, patchMissionAcceptanceMetadata, deleteMission, getMission, listAllMissions, patchMission, type MissionData, type MissionWriteInput } from '@/api/taskMissionApi';
import { fetchBusinessTree, getSelectableBusinessTreeCascaderOptions } from '@/api/parentBusinessApi';
import { fetchIterations, formatIterationOptionLabel } from '@/api/iterationApi';
import { fetchUsersList } from '@/api/requirementApi';
import type { EntityView } from '@/components/advanced-entity/advancedEntityTypes';
import type { TaskGateway } from './taskManagementGateway';
import type { IndependentTask, TaskContext, TaskDraft } from './taskManagementModel';

const datePart = (value?: string | null) => value ? value.slice(0, 10) : null;
// Acceptance timestamps are UTC boundaries of Shanghai calendar days. The
// due boundary is exclusive and must not display as the following day.
export function acceptanceDate(value?: string | null, exclusive = false): string | null {
    if (!value) return null;
    const timestamp = Date.parse(value);
    if (!Number.isFinite(timestamp)) return null;
    return new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(timestamp - (exclusive ? 1 : 0)));
}
const plannedAt = (value: string | null) => value ? new Date(`${value}T00:00:00.000Z`).toISOString() : null;

export function missionToTask(mission: MissionData, _context: TaskContext): IndependentTask {
    const leadBusiness = mission.businesses?.find(item => item.businessType === 'LEAD')?.businessId ?? '';
    const ownerMember = mission.members?.find(item => item.memberType === 'OWNER');
    const owner = ownerMember?.userId ?? mission.assigneeUserId ?? '';
    const people = [...(mission.members ?? []), mission.creator]
        .filter((member): member is NonNullable<typeof member> => Boolean(member?.userId))
        .map(member => ({ value: member.userId, label: member.username?.trim() || member.userKey?.trim() || undefined, avatarUrl: member.avatarUrl?.trim() || undefined }));
    // Legacy system-created descriptions stored a bare source URL. Convert it
    // to ordinary rich text so the shared description editor keeps it clickable.
    let description = mission.description ?? '';
    if (mission.taskType === 'acceptance' && /^https?:\/\/[^\s<>]+$/.test(description)) {
        const escaped = description.replace(/[&<>"']/g, char => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[char]!));
        description = `<p><a href="${escaped}" target="_blank" rel="noopener noreferrer">需求链接：${escaped}</a></p>`;
    }
    return {
        id: mission.id,
        taskType: mission.taskType ?? 'normal',
        acceptance: mission.acceptance,
        acceptanceResult: mission.taskType === 'acceptance' ? mission.acceptance?.result ?? mission.acceptanceResult ?? null : null,
        missionNo: mission.missionNo,
        source: 'independent',
        spaceId: mission.spaceId,
        title: mission.title,
        description,
        priority: mission.priority,
        status: mission.status,
        businessLineId: leadBusiness,
        collaborationBusinessIds: (mission.businesses ?? []).filter(item => item.businessType === 'COLLABORATION').map(item => item.businessId),
        iterationId: mission.iterationId || null,
        assigneeId: owner,
        assigneeName: ownerMember?.username?.trim() || ownerMember?.userKey?.trim() || undefined,
        assigneeAvatarUrl: ownerMember?.avatarUrl?.trim() || undefined,
        participantIds: (mission.members ?? []).filter(item => item.memberType === 'PARTICIPANT').map(item => item.userId),
        followerIds: (mission.members ?? []).filter(item => item.memberType === 'WATCHER').map(item => item.userId),
        estimate: mission.estimateDays,
        startDate: mission.taskType === 'acceptance' ? acceptanceDate(mission.plannedStartAt) : datePart(mission.plannedStartAt),
        endDate: mission.taskType === 'acceptance' ? acceptanceDate(mission.plannedEndAt, true) : datePart(mission.plannedEndAt),
        creatorId: mission.createdBy,
        creatorName: mission.creator?.username?.trim() || mission.creator?.userKey?.trim() || undefined,
        creatorAvatarUrl: mission.creator?.avatarUrl?.trim() || undefined,
        createdAt: mission.createdAt,
        updatedAt: mission.updatedAt,
        completedAt: mission.completedAt ?? undefined,
        version: Date.parse(mission.updatedAt) || 0,
        people,
        files: [],
        activity: [],
        permissions: { edit: true, delete: true },
    };
}

export function taskDraftToMissionInput(draft: TaskDraft): MissionWriteInput {
    const businesses: MissionWriteInput['businesses'] = [];
    if (draft.businessLineId) businesses.push({ businessId: draft.businessLineId, businessType: 'LEAD' });
    for (const businessId of draft.collaborationBusinessIds) {
        if (businessId && businessId !== draft.businessLineId) businesses.push({ businessId, businessType: 'COLLABORATION' });
    }
    const members: MissionWriteInput['members'] = [];
    if (draft.assigneeId) members.push({ userId: draft.assigneeId, memberType: 'OWNER' });
    for (const userId of draft.participantIds) {
        if (userId && userId !== draft.assigneeId) members.push({ userId, memberType: 'PARTICIPANT' });
    }
    for (const userId of draft.followerIds) {
        if (userId && userId !== draft.assigneeId && !draft.participantIds.includes(userId)) members.push({ userId, memberType: 'WATCHER' });
    }
    return {
        title: draft.title.trim(),
        description: draft.description,
        priority: draft.priority,
        status: draft.status,
        iterationId: draft.iterationId ?? '',
        estimateDays: draft.estimate,
        plannedStartAt: plannedAt(draft.startDate),
        plannedEndAt: plannedAt(draft.endDate),
        businesses,
        members,
    };
}

const unavailable = async (): Promise<never> => { throw new Error('Mission 文档接口尚未在后端路由中提供'); };

export function createMissionTaskGateway(): TaskGateway {
    const savedViews = new Map<string, EntityView>();
    return {
        upload: unavailable,
        async options(context) {
            const [users, tree, iterations] = await Promise.all([
                fetchUsersList({ status: 'ACTIVE', page: 1, pageSize: 200 }),
                fetchBusinessTree(context.spaceId),
                fetchIterations(),
            ]);
            return {
                canCreate: true,
                users: (users.list ?? []).map(user => ({ value: user.id, label: user.username || user.userKey || user.id, avatarUrl: user.avatarUrl || undefined })),
                businessLines: getSelectableBusinessTreeCascaderOptions(tree.list ?? []),
                iterations: (iterations.list ?? []).map(iteration => ({ value: iteration.id ?? `${iteration.iterationType}-${iteration.year}-${iteration.sequence}`, label: formatIterationOptionLabel(iteration), startDate: iteration.startDate, endDate: iteration.endDate })),
            };
        },
        async list(context) { return (await listAllMissions(context.spaceId)).map(item => missionToTask(item, context)); },
        async get(context, id) { return missionToTask(await getMission(id), context); },
        async create(context, draft) { return missionToTask(await createMission({ ...taskDraftToMissionInput(draft), spaceId: context.spaceId }), context); },
        async update(context, id, _version, draft) {
            const input: MissionWriteInput = taskDraftToMissionInput(draft);
            if ('taskType' in draft && draft.taskType === 'acceptance') {
                // Review schedules use Shanghai dates and an exclusive end boundary.
                input.plannedStartAt = draft.startDate ? new Date(`${draft.startDate}T00:00:00+08:00`).toISOString() : null;
                input.plannedEndAt = draft.endDate ? new Date(Date.parse(`${draft.endDate}T00:00:00+08:00`) + 86400000).toISOString() : null;
            }
            return missionToTask(await patchMission(id, input, 'taskType' in draft && draft.taskType === 'acceptance' ? { skipErrorToast: true } : undefined), context);
        },
        async updateMetadata(context, id, input) { return missionToTask(await patchMissionAcceptanceMetadata(id, input), context); },
        async remove(_context, id) { await deleteMission(id); },
        addFile: unavailable,
        removeFile: unavailable,
        comment: unavailable,
        async views(context) { return [...savedViews.values()].filter(view => view.spaceId === context.spaceId && view.ownerUserId === context.userId); },
        async saveView(context, view) { const next = { ...view, spaceId: context.spaceId, ownerUserId: context.userId }; savedViews.set(next.id, next); return next; },
        async removeView(context, id) { const view = savedViews.get(id); if (view?.spaceId === context.spaceId && view.ownerUserId === context.userId) savedViews.delete(id); },
    };
}

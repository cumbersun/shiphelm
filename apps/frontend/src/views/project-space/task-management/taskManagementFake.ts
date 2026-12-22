import type { EntityView } from '@/components/advanced-entity/advancedEntityTypes';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import type { TaskGateway } from './taskManagementGateway';
import { canTransition, taskPermissions, validateTask, type TaskContext, type IndependentTask, type TaskActivity } from './taskManagementModel';
/** Explicit development/test fake, never a production persistence layer. Reload clears it. */
export function createTaskFake(): TaskGateway {
    const tasks = new Map<string, IndependentTask>();
    const savedViews = new Map<string, EntityView>();
    const copy = <T,>(value: T): T => structuredClone(value);
    const get = (context: TaskContext, id: string) => {
        const task = tasks.get(id);
        if (!task || task.spaceId !== context.spaceId) throw new Error('任务不存在或不可见');
        return task;
    };
    const writable = (context: TaskContext, id: string, version: number) => {
        const task = get(context, id);
        if (!taskPermissions(task, context).edit) throw new Error('无权编辑任务');
        if (task.version !== version) throw new Error('任务已更新，请刷新后重试');
        return task;
    };
    const event = (context: TaskContext, task: IndependentTask, content: string) => {
        task.version += 1;
        task.updatedAt = new Date(Math.max(Date.now(), Date.parse(task.updatedAt) + 1)).toISOString();
        task.activity.unshift({ id: createRuntimeUuid(), authorId: context.userId, authorName: context.userName, content, createdAt: task.updatedAt, mentionIds: [], kind: 'event' });
    };
    return {
        async upload(_context, file) { return { name: file.name, url: URL.createObjectURL(file) }; },
        async options(context) { return { canCreate: true, users: [{ value: context.userId, label: context.userName }, { value: 'demo-colleague', label: '示例协作者' }], businessLines: [{ value: 'demo-business', label: '示例业务线' }], iterations: [{ value: 'demo-iteration', label: '示例迭代' }] }; },
        async list(context) { return copy([...tasks.values()].filter(task => task.spaceId === context.spaceId)); },
        async get(context, id) { return copy(get(context, id)); },
        async create(context, draft) {
            if (!context.spaceId || !context.userId) throw new Error('请先选择空间并登录');
            const errors = validateTask(draft);
            if (Object.keys(errors).length) throw new Error(Object.values(errors)[0]);
            const now = new Date().toISOString();
            const task: IndependentTask = { ...copy(draft), title: draft.title.trim(), status: 'pending', id: createRuntimeUuid(), spaceId: context.spaceId, source: 'independent', creatorId: context.userId, createdAt: now, updatedAt: now, version: 0, files: [], activity: [], permissions: { edit: true, delete: true } };
            event(context, task, '创建了任务'); tasks.set(task.id, task); return copy(task);
        },
        async update(context, id, version, draft) {
            const task = writable(context, id, version);
            const errors = validateTask(draft);
            if (Object.keys(errors).length) throw new Error(Object.values(errors)[0]);
            if (task.status !== draft.status && !canTransition(task.status, draft.status)) throw new Error('不允许该状态转换');
            // Whitelist editable fields: callers cannot overwrite identity, permissions or artifacts.
            for (const key of ['title', 'description', 'status', 'priority', 'businessLineId', 'collaborationBusinessIds', 'iterationId', 'assigneeId', 'participantIds', 'estimate', 'startDate', 'endDate', 'followerIds'] as const) {
                Object.assign(task, { [key]: copy(draft[key]) });
            }
            task.title = task.title.trim();
            if (task.status === 'completed' && !task.completedAt) task.completedAt = new Date().toISOString();
            event(context, task, '更新了任务'); return copy(task);
        },
        async remove(context, id, version) { const task = writable(context, id, version); if (!taskPermissions(task, context).delete) throw new Error('该任务不允许删除'); tasks.delete(id); },
        async addFile(context, id, version, file) {
            const task = writable(context, id, version);
            if (file.kind === 'document' && task.status === 'completed') throw new Error('已完成任务的产出文档受保护');
            const url = new URL(file.url);
            if (!['https:', 'http:', 'blob:'].includes(url.protocol)) throw new Error('请使用有效的 HTTP(S) 链接');
            task.files.push({ ...file, id: createRuntimeUuid(), protected: file.kind === 'document' }); event(context, task, '添加了附件或文档');
        },
        async removeFile(context, id, version, fileId) {
            const task = writable(context, id, version), file = task.files.find(item => item.id === fileId);
            if (!file) throw new Error('文档不存在');
            if (file.kind === 'document' && task.status === 'completed') throw new Error('已完成任务的产出文档受保护');
            task.files = task.files.filter(item => item.id !== fileId); event(context, task, '删除了附件或文档');
        },
        async comment(context, id, content, mentionIds, parentId) {
            const task = get(context, id);
            if (!content.trim() || content.length > 1000) throw new Error('评论不能为空，最多 1000 字');
            if (parentId && !task.activity.some(item => item.id === parentId && item.kind === 'comment')) throw new Error('回复的评论不存在');
            const activity: TaskActivity = { id: createRuntimeUuid(), content: content.trim(), authorId: context.userId, authorName: context.userName, createdAt: new Date().toISOString(), mentionIds, parentId, kind: 'comment' };
            task.activity.unshift(activity); task.version += 1; return copy(activity);
        },
        async views(context) { return copy([...savedViews.values()].filter(view => view.spaceId === context.spaceId && view.ownerUserId === context.userId)); },
        async saveView(context, view) { const previous = savedViews.get(view.id); if (previous && (previous.ownerUserId !== context.userId || previous.spaceId !== context.spaceId)) throw new Error('无权修改视图'); const next = { ...copy(view), spaceId: context.spaceId, ownerUserId: context.userId }; savedViews.set(next.id, next); return copy(next); },
        async removeView(context, id) { if (savedViews.get(id)?.ownerUserId !== context.userId || savedViews.get(id)?.spaceId !== context.spaceId) throw new Error('无权删除视图'); savedViews.delete(id); },
    };
}

import type { MissionAcceptanceMetadataInput } from '@/api/taskMissionApi';
import type { EntityView } from '@/components/advanced-entity/advancedEntityTypes';
import type { IndependentTask, TaskActivity, TaskContext, TaskDraft, TaskFile, TaskOptions } from './taskManagementModel';
/** Task UI port. Mission CRUD uses the real adapter; mock-only document operations remain for local demos. */
export interface TaskGateway {
    upload(context: TaskContext, file: File): Promise<{ name: string; url: string }>;
    options(context: TaskContext): Promise<TaskOptions>;
    list(context: TaskContext): Promise<IndependentTask[]>;
    get(context: TaskContext, id: string): Promise<IndependentTask>;
    create(context: TaskContext, draft: TaskDraft): Promise<IndependentTask>;
    update(context: TaskContext, id: string, version: number, draft: TaskDraft): Promise<IndependentTask>;
    updateMetadata?(context: TaskContext, id: string, input: MissionAcceptanceMetadataInput): Promise<IndependentTask>;
    remove(context: TaskContext, id: string, version: number): Promise<void>;
    addFile(context: TaskContext, id: string, version: number, file: Omit<TaskFile, 'id' | 'protected'>): Promise<void>;
    removeFile(context: TaskContext, id: string, version: number, fileId: string): Promise<void>;
    comment(context: TaskContext, id: string, content: string, mentionIds: string[], parentId?: string): Promise<TaskActivity>;
    views(context: TaskContext): Promise<EntityView[]>;
    saveView(context: TaskContext, view: EntityView): Promise<EntityView>;
    removeView(context: TaskContext, id: string): Promise<void>;
}

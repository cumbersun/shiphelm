import { type RecordMetadata } from '@/components/ui/record-columns';
export type Role = 'admin' | 'member';
export type Status = 'active' | 'disabled';
export interface User {
    id: string;
    name: string;
    accountLabel: string;
    avatarUrl?: string;
    membershipStatus?: Status;
    accountAvailable?: boolean;
}
export interface HarnessIdentity { user: User; user_key: string; userId: string; harness_role: 'admin' | 'editor' | 'viewer' }
export interface Me {
    harnessRole?: HarnessIdentity['harness_role'];
    user: User;
    role: Role;
    moduleKeys: string[];
    membershipVersion: number;
}
export interface Member extends RecordMetadata {
    user: User;
    role: Role;
    status: Status;
    moduleKeys: string[];
    version: number;
    accountAvailable: boolean;
    createdAt: string;
    updatedAt: string;
}
export interface Mutation {
    role: Role;
    status: Status;
    moduleKeys: string[];
    expectedVersion: number;
}
export interface Snapshot {
    role: Role;
    status: Status;
    moduleKeys: string[];
    version: number;
}
export interface Audit {
    resourceType?: string;
    id: string;
    operationId: string;
    action: string;
    actorId?: string;
    actorLabel: string;
    actorAvatarUrl?: string;
    targetAvatarUrl?: string;
    targetLabel: string;
    resourceId: string;
    source: string;
    summary: string;
    createdAt: string;
    beforeState?: Snapshot | Record<string, unknown>;
    afterState: Snapshot | Record<string, unknown>;
}
export interface Page<T> {
    items: T[];
    total: number;
    page: number;
    pageSize: number;
}

export type WorkItemTagKind = 'SYSTEM' | 'CUSTOM';

export interface WorkItemTag {
    id: string;
    spaceId?: string;
    name: string;
    code?: string;
    kind: WorkItemTagKind;
    createdAt: number;
    updatedAt: number;
}

export interface WorkItemTagsResponse {
    tags: WorkItemTag[];
}

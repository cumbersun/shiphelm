export interface MemberOption {
    id: string;
    name: string;
    avatarUrl?: string;
    department: string;
    title?: string;
}

export interface GroupRecord {
    id: string;
    name: string;
    description: string;
    memberIds: string[];
    businessLineIds: string[];
    updatedAt: string;
}

export interface GroupDraft {
    name: string;
    description: string;
    memberIds: string[];
    businessLineIds: string[];
}

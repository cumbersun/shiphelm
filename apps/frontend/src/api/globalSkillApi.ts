import { useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';

export interface UserSkillItem {
    id: string;
    skillKey: string;
    name: string;
    displayName?: string;
    description?: string;
    visibility: 'PUBLIC' | 'PRIVATE';
    status: string;
    category?: string;
}

export interface UserSkillsResponse {
    total: number;
    list: UserSkillItem[];
}

export function useUserSkillsQuery() {
    return useQuery({
        queryKey: ['user-skills'],
        queryFn: async () => {
            const { data } = await request.get<UserSkillsResponse>('/api/user/skills');
            return data;
        },
    });
}

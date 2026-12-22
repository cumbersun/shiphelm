import { useState, type ComponentProps } from 'react';
import { useUsersQuery } from '@/api/requirementApi';
import { AgentComposer } from './AgentComposer';

type Props = Omit<
    ComponentProps<typeof AgentComposer>,
    | 'mentionQuery'
    | 'mentionCandidates'
    | 'isFetchingMentions'
    | 'onMentionQueryChange'
>;

/** Agent 专用连接层：复用平台用户查询，但不把业务 API 耦合进输入组件。 */
export function AgentComposerWithUserLookup(props: Props) {
    const [mentionQuery, setMentionQuery] = useState<string | null>(null);
    const { data, isFetching } = useUsersQuery(
        {
            keyword: mentionQuery ?? '',
            status: 'ACTIVE',
            page: 1,
            pageSize: 8,
        },
        { enabled: mentionQuery !== null, staleTime: 3000 },
    );

    return (
        <AgentComposer
            {...props}
            mentionQuery={mentionQuery}
            mentionCandidates={data?.list ?? []}
            isFetchingMentions={isFetching}
            onMentionQueryChange={setMentionQuery}
        />
    );
}

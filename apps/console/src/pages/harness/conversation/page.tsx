import { useMemo } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { EmptyState } from '@/components/states';
import type { HarnessClient } from '../api';
import type { Catalog, Identity } from '../types';
import { currentExperts } from '../list';
import { Trial } from './trial';
import { entrySpaceId, fetchCodriveSpaces } from './spaces';
import { downloadTrialArtifact } from './download';
import type { Bridge, TrialContext } from './types';
import './style.css';

function save(blob: Blob, name: string) {
    const url = URL.createObjectURL(blob), link = document.createElement('a');
    link.href = url; link.download = name;
    try { link.click(); } finally { URL.revokeObjectURL(url); }
}

/** Same owned-run bridge as ISH; the server checks identity and scope on every call. */
export function conversationBridge(client: HarnessClient, initialSpaceId: string): Bridge {
    return {
        initialSpaceId, loadSpaces: fetchCodriveSpaces,
        request: client.request,
        async previewUpload(context, fileId, signal) {
            return (await client.raw('trial/uploads/preview', {...context, fileId}, signal)).json();
        },
        async upload(context, files, signal) {
            const form = new FormData();
            for (const file of files) form.append('files', file);
            return (await client.raw(`trial/uploads?${new URLSearchParams(context)}`, form, signal)).json();
        },
        downloadUpload: (context, fileId, name, isCurrent) => downloadTrialArtifact({
            context, id: fileId, path: name, isCurrent, save,
            request: () => client.raw('trial/uploads/download', {...context, fileId}),
        }),
        download: (context, id, path, isCurrent) => downloadTrialArtifact({
            context, id, path, isCurrent, save,
            request: body => client.raw('trial/files/download', body),
        }),
    };
}

export function ConversationPage({client, catalog, identity, enabled, trialOnly = false}: {
    client: HarnessClient; catalog: Catalog; identity: Identity; enabled: boolean; trialOnly?: boolean;
}) {
    const [params, setParams] = useSearchParams();
    const initialSpace = entrySpaceId(`?${params}`);
    const bridge = useMemo(() => conversationBridge(client, initialSpace), [client, initialSpace]);
    const experts = currentExperts(catalog.experts).filter(row => row.active && (!row.lifecycle || row.lifecycle.state === 'enabled'));
    const selected = params.get('expert');
    const selectedExpert = selected && experts.some(row => row.key === selected) ? selected : experts[0]?.key ?? '';
    const thread = params.get('thread') ?? '';
    const invalidThreadEntry = !!thread && (
        !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(thread) ||
        !selected || selectedExpert !== selected ||
        (params.has('spaceId') && !!params.get('spaceId') && !initialSpace)
    );
    const routeContext = {expert: selectedExpert, spaceId: initialSpace, threadId: thread};
    function navigate(context: TrialContext, replace: boolean) {
        setParams(previous => {
            const next = new URLSearchParams(previous);
            next.set('expert', context.expert);
            if (context.spaceId) next.set('spaceId', context.spaceId); else next.delete('spaceId');
            if (context.threadId) next.set('thread', context.threadId); else next.delete('thread');
            return next;
        }, {replace});
    }
    return <>
        <PageHeader title="对话试用" action={!trialOnly && <Button asChild variant="subtle"><Link to={`/harness?${params}`}>专家配置</Link></Button>} />
        {!enabled ? <EmptyState message="当前环境尚未开启对话试用"/> : !experts.length ? <EmptyState message="暂无可试用的专家"/> : invalidThreadEntry ? <EmptyState message="对话入口无效，请从对话记录重新打开"/> :
            <div className="harness-chat"><Trial key={`${identity.username}:${identity.role}`} bridge={bridge} experts={experts} identity={identity}
                routeContext={routeContext} onNavigate={navigate}/></div>}
    </>;
}

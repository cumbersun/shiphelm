import { useEffect, useMemo, useRef, useState } from 'react';
import { LocalGatewayError, localGet, type Conversation, type Workspace } from './api';
import { readConversationMemory, writeConversationMemory } from './conversationMemory';

export const taskWorkspaceMemoryKey = (scope?: string, gatewayID?: string) => scope && gatewayID
    ? `execution-workspace:v1:${scope}:${encodeURIComponent(gatewayID)}` : undefined;

function rememberedWorkspace(key?: string) {
    const value = readConversationMemory<unknown>(key);
    return typeof value === 'string' && value.trim().length > 0 ? value : undefined;
}

type Choice = { device: string; ref?: string; sourceConversation?: string; inherited?: boolean };
type Resolution = { key: string; workspace?: Workspace; checked: boolean; online: boolean; unavailable: boolean; missingExecutionAPI?: boolean };

/** Directory preferences are local to an account/task/device; browsing history never writes them. */
export function useTaskWorkspace(scope: string | undefined, gatewayID: string | undefined, selected: string, conversation: Conversation | undefined, refresh: number, enabled = true) {
    const memoryKey = taskWorkspaceMemoryKey(scope, gatewayID);
    const device = JSON.stringify([scope, gatewayID]);
    const remembered = useMemo(() => rememberedWorkspace(memoryKey), [memoryKey]);
    const [choice, setChoice] = useState<Choice>();
    const [epoch, setEpoch] = useState(0);
    const draft = choice?.device === device ? choice : { device, ref: remembered };
    const ref = selected ? (conversation?.id === selected ? conversation.workspace_ref ?? undefined : undefined) : draft.ref;
    const sourceConversation = selected || draft.sourceConversation || '';
    const loaded = !selected || conversation?.id === selected;
    const key = JSON.stringify([device, selected, ref, sourceConversation]);
    const currentKey = useRef(key);
    currentKey.current = key;
    const revision = useRef(0);
    const [resolution, setResolution] = useState<Resolution>();
    const [connection, setConnection] = useState<{ device: string; online: boolean }>();
    const workspaceCache = useRef(new Map<string, Workspace>());
    const [saveFailed, setSaveFailed] = useState(false);

    useEffect(() => {
        if (!enabled || !loaded) return;
        let disposed = false;
        let probing = false;
        const version = ++revision.current;
        const current = () => !disposed && version === revision.current && key === currentKey.current;
        const probe = async () => {
            if (probing) return;
            probing = true;
            try {
                const query = new URLSearchParams({ conversation_id: sourceConversation, ...(ref ? { workspace_ref: ref } : {}) });
                const workspace = await localGet<Workspace>(`/workspaces/resolve?${query}`);
                if (!current()) return;
                // Freeze the actual default/inherited directory before first send, including null platform refs.
                if (!selected && !ref) setChoice({ device, ref: workspace.workspace_ref, inherited: draft.inherited });
                workspaceCache.current.set(key, workspace);
                setConnection({ device, online: true });
                setResolution({ key, workspace, checked: true, online: true, unavailable: false });
            } catch (error) {
                if (!current()) return;
                const unavailable = error instanceof LocalGatewayError && error.message === 'workspace_unavailable';
                workspaceCache.current.delete(key);
                setConnection({ device, online: unavailable });
                setResolution({ key, checked: true, online: unavailable, unavailable, missingExecutionAPI: error instanceof LocalGatewayError && error.status === 404 && error.message === '当前 Gateway 缺少目录接口，请更新后重启' });
            } finally { probing = false; }
        };
        void probe();
        const timer = setInterval(() => { void probe(); }, 5000);
        return () => { disposed = true; revision.current++; clearInterval(timer); };
    }, [key, loaded, refresh, epoch, enabled]);

    useEffect(() => {
        if (!draft.inherited) return;
        const timer = setTimeout(() => setChoice((value) => value?.device === device ? { ...value, inherited: false } : value), 4000);
        return () => clearTimeout(timer);
    }, [device, draft.inherited]);

    const current = resolution?.key === key && loaded ? resolution : undefined;
    const remember = (workspaceRef: string, targetKey = memoryKey) => {
        setSaveFailed(!writeConversationMemory(targetKey, workspaceRef));
    };
    return {
        memoryKey, workspace: current?.workspace ?? (loaded ? workspaceCache.current.get(key) : undefined),
        connectionChecked: connection?.device === device,
        checked: current?.checked ?? false, online: connection?.device === device ? connection.online : false,
        ready: !!current?.workspace, unavailable: current?.unavailable ?? false,
        missingExecutionAPI: current?.missingExecutionAPI ?? false, pendingRef: ref, inherited: !selected && draft.inherited,
        saveFailed, remember,
        beginSelection: () => {
            const version = ++revision.current;
            const isCurrent = () => version === revision.current && key === currentKey.current;
            return { isCurrent, finish: () => { if (isCurrent()) setEpoch((value) => value + 1); } };
        },
        inherit: () => {
            revision.current++;
            setEpoch((value) => value + 1);
            // A new device cannot inherit another binding's local directory reference.
            if (conversation?.gateway_id && conversation.gateway_id !== gatewayID) {
                setChoice({ device, ref: remembered });
                return;
            }
            const next = current?.workspace?.workspace_ref || ref;
            setChoice({ device, ref: next, sourceConversation: !next && selected ? selected : undefined, inherited: !!(next || selected) });
        },
        accept: (workspace: Workspace) => {
            revision.current++;
            setEpoch((value) => value + 1);
            if (!selected) setChoice({ device, ref: workspace.workspace_ref });
            remember(workspace.workspace_ref);
        },
    };
}

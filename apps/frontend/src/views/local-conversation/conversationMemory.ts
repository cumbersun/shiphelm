import { useEffect, useRef, useState } from 'react';
import type { HubItem, RequestContextChoice } from './RequestContextPicker';

export function readConversationMemory<T>(key: string | undefined): T | undefined {
    if (!key) return;
    try { return JSON.parse(localStorage.getItem(key) || 'null') ?? undefined; } catch { return; }
}
export function writeConversationMemory(key: string | undefined, value: unknown): boolean {
    if (!key) return true;
    try { localStorage.setItem(key, JSON.stringify(value)); return true; } catch { return false; }
}
export const conversationMemoryKey = (scope: string | undefined, conversation: string, kind: string) => scope ? `execution-memory:v1:${scope}:${encodeURIComponent(conversation || 'draft')}:${kind}` : undefined;

export type ExecutionPreference = { provider: string; model: string; permissionMode: 'ask' | 'auto' | 'full' };
export const executionPreferenceKey = (userID?: string) => userID ? `execution-preference:v1:${encodeURIComponent(userID)}` : undefined;
export function readExecutionPreference(key?: string): ExecutionPreference | undefined {
    const value = readConversationMemory<ExecutionPreference>(key);
    if (!value || !['codex', 'cursor', 'claude'].includes(value.provider) || typeof value.model !== 'string' || !['ask', 'auto', 'full'].includes(value.permissionMode)) return;
    return value;
}

type Draft = { text: string; context: RequestContextChoice };
const emptyDraft = (): Draft => ({ text: '', context: { skills: [] } });
const isItem = (item: HubItem) => item && typeof item.id === 'string' && typeof item.name === 'string';
function readDraft(key?: string): Draft {
    const stored = readConversationMemory<Draft>(key);
    if (!stored || typeof stored.text !== 'string' || !Array.isArray(stored.context?.skills) || !stored.context.skills.every(isItem)) return emptyDraft();
    if (stored.context.agent && (!isItem(stored.context.agent) || (stored.context.agent.skills && (!Array.isArray(stored.context.agent.skills) || !stored.context.agent.skills.every(isItem))))) return emptyDraft();
    if (stored.context.materials && (!Array.isArray(stored.context.materials) || !stored.context.materials.every(isItem))) return emptyDraft();
    if (stored.context.permissionMode && !['ask', 'auto', 'full'].includes(stored.context.permissionMode)) stored.context.permissionMode = 'ask';
    return stored;
}

// Persist only draft text and resource metadata, never credentials or instruction bodies.
export function useConversationDraft(scope: string | undefined, selected: string, newConversation = !selected, preference?: { key?: string; provider?: string }) {
    const cache = useRef(new Map<string, Draft>());
    const [, refresh] = useState(0);
    const [saveFailed, setSaveFailed] = useState(false);
    const permissionKey = conversationMemoryKey(scope, '', 'last-permission');
    const initialized = useRef(new Set<string>());
    const rememberedPermission = () => {
        if (preference) {
            const saved = readExecutionPreference(preference.key);
            return saved && saved.provider === preference.provider ? saved.permissionMode : 'ask';
        }
        const value = readConversationMemory<unknown>(permissionKey);
        return value === 'full' || value === 'auto' ? value : 'ask';
    };
    const read = (id: string) => {
        if (!cache.current.has(id)) cache.current.set(id, readDraft(conversationMemoryKey(scope, id, 'draft')));
        return cache.current.get(id)!;
    };
    const write = (id: string, value: Draft) => {
        cache.current.set(id, value);
        setSaveFailed(!writeConversationMemory(conversationMemoryKey(scope, id, 'draft'), value));
        refresh((n) => n + 1);
    };
    const current = read(selected);
    useEffect(() => {
        if (newConversation && (!preference || preference.provider) && (preference ? !initialized.current.has(selected) : current.context.permissionMode === undefined)) {
            initialized.current.add(selected);
            write(selected, { ...current, context: { ...current.context, permissionMode: rememberedPermission() } });
        }
    }, [selected, newConversation, current, preference?.provider]);
    return {
        ...current, saveFailed,
        setText: (text: string) => write(selected, { ...read(selected), text }),
        setContext: (context: RequestContextChoice) => write(selected, { ...read(selected), context }),
        clear: (id: string) => write(id, emptyDraft()),
        setPermission: (id: string, permissionMode: RequestContextChoice['permissionMode']) => write(id, { ...read(id), context: { ...read(id).context, permissionMode } }),
        choosePermission: (permissionMode: RequestContextChoice['permissionMode']) => {
            write(selected, { ...read(selected), context: { ...read(selected).context, permissionMode } });
            if (!preference && !writeConversationMemory(permissionKey, permissionMode)) setSaveFailed(true);
        },
        inheritPermission: (id: string) => write(id, { ...read(id), context: { ...read(id).context, permissionMode: rememberedPermission() } }),
        clearSent: (id: string, sent: Draft) => {
            const latest = read(id);
            write(id, {
                text: latest.text === sent.text ? '' : latest.text,
                context: JSON.stringify(latest.context) === JSON.stringify(sent.context) ? { skills: [], permissionMode: latest.context.permissionMode } : latest.context,
            });
        },
    };
}

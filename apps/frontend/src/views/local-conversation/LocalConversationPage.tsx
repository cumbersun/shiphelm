import { useEffect, useRef, useState } from 'react';
import { Button } from '@gate/gate-ui';
import { request } from '@/utils/request';
import { EmptyState } from '@/ui/EmptyState';
import { ConversationSession, openLocalSocket, type Snapshot } from './session';
import { conversationAPI as api, get } from './api';

const root = '/api/execution';

export default function LocalConversationPage() {
    const [state, setState] = useState<Snapshot>({ messages: [], text: '', busy: true, status: '加载中' });
    const [content, setContent] = useState('');
    const session = useRef<ConversationSession>();
    const initial = useRef<Promise<string>>();
    useEffect(() => {
        let disposed = false;
        if (!initial.current) initial.current = (async () => {
            const params = new URLSearchParams(location.search);
            const id = params.get('conversation_id');
            if (id) { await get(`/conversations/${id}`); return id; }
            const workspaceRef = params.get('workspace_ref');
            const { data } = await request.post(`${root}/conversations`, { ...(workspaceRef ? { workspace_ref: workspaceRef } : {}), provider: 'codex', title: 'Codex 对话' });
            params.set('conversation_id', data.id);
            history.replaceState(null, '', `${location.pathname}?${params}`);
            return data.id as string;
        })();
        initial.current.then((id) => {
            if (disposed) return;
            const current = new ConversationSession(id, api, openLocalSocket, setState);
            session.current = current;
            void current.load();
        }).catch((error) => { if (!disposed) setState((previous) => ({ ...previous, status: error.message ?? '会话加载失败' })); });
        return () => { disposed = true; session.current?.close(); };
    }, []);
    return <main className="mx-auto max-w-3xl p-6">
        <h1>Codex 对话</h1>
        <p role="status">{state.status}</p>
        <section aria-label="对话消息" aria-live="polite" className="min-h-48 whitespace-pre-wrap">
            {!state.messages.length && !state.text && !state.busy ? <EmptyState /> : null}
            {state.hasOlder && <button type="button" disabled={state.loadingOlder} onClick={() => { void session.current?.loadOlder(); }}>{state.loadingOlder ? '加载中…' : state.olderError ? '加载失败，点击重试' : '加载更早的对话'}</button>}
            {state.messages.map((message) => <article key={message.id}><p>{message.role === 'user' ? '你' : 'Codex'}</p><p>{message.content}</p></article>)}
            {state.text ? <article><p>Codex</p><p>{state.text}</p></article> : null}
        </section>
        <form onSubmit={(event) => { event.preventDefault(); void session.current?.send(content).then((sent) => { if (sent) setContent(''); }); }}>
            <label htmlFor="local-codex-message">消息</label>
            <textarea id="local-codex-message" className="block w-full" rows={4} value={content} disabled={state.busy} onChange={(event) => setContent(event.target.value)} />
            <Button htmlType="submit" disabled={state.busy || !content.trim()}>发送</Button>
        </form>
    </main>;
}

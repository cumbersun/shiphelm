/** System-browser consent page; login and SSO restoration are owned by AuthGuard. @owner Codrive */
import { useEffect, useState } from 'react';
import { Avatar, Button } from '@gate/gate-ui';
import { IconArrowRight, IconCheck } from '@/ui/icons';
import './CosignalAuthorizePage.css';
import codriveLogo from '@/assets/logo.png';
import cosignalLogo from '@/assets/cosignal-logo.svg';
import { useLocation } from 'react-router-dom';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

interface PendingAuthorization {
    request_id: string;
    client_name: string;
    scope: string;
}

const BASE_URL = (import.meta.env.VITE_API_BASE_URL as string | undefined) ?? '';
const scopeLabels: Record<string, string> = {
    openid: '识别你的 Codrive 账号',
    'requirements:read': '读取你有权限访问的需求',
    'workflow:write': '向你有权限操作的流程节点登记调研材料',
};

export function CosignalAuthorizePage() {
    const { search } = useLocation();
    const user = useCurrentUserStore((state) => state.user);
    const [pending, setPending] = useState<PendingAuthorization | null>(null);
    const [error, setError] = useState('');
    const [failedAvatar, setFailedAvatar] = useState<string>();
    const [submitting, setSubmitting] = useState(false);

    useEffect(() => {
        const controller = new AbortController();
        setPending(null);
        setError('');
        void fetch(`${BASE_URL}/api/oauth/authorize${search}`, {
            credentials: 'include', signal: controller.signal,
        }).then(async (response) => {
            if (!response.ok) throw new Error('授权请求无效或已过期，请返回 Cosignal 重新登录。');
            const data = await response.json() as PendingAuthorization;
            if (!controller.signal.aborted) setPending(data);
        }).catch((cause: unknown) => {
            if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : '加载授权请求失败');
        });
        return () => controller.abort();
    }, [search]);

    async function consent(allow: boolean) {
        if (!pending || submitting) return;
        setSubmitting(true);
        setError('');
        try {
            const response = await fetch(`${BASE_URL}/api/oauth/consent`, {
                method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ request_id: pending.request_id, allow }),
            });
            if (!response.ok) throw new Error('授权请求已失效，请返回 Cosignal 重新登录。');
            const data = await response.json() as { redirect_uri: string };
            const target = new URL(data.redirect_uri);
            if (target.origin !== 'http://127.0.0.1:43189' || target.pathname !== '/oauth/callback') {
                throw new Error('授权回调地址无效');
            }
            window.location.assign(target.href);
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : '授权失败');
            setSubmitting(false);
        }
    }

    return (
        <main className="cosignal-consent-page">
            <section className="cosignal-consent-card" aria-labelledby="cosignal-consent-title">
                <div className="cosignal-consent-apps" aria-label="使用 Codrive 授权 Cosignal">
                    <div className="cosignal-consent-app"><div className="cosignal-consent-logo"><img src={codriveLogo} alt="Codrive" /></div><span>Codrive</span></div>
                    <IconArrowRight className="cosignal-consent-app-arrow" size={20} stroke={1.5} aria-hidden="true" />
                    <div className="cosignal-consent-app"><div className="cosignal-consent-logo cosignal-consent-logo--cosignal"><img src={cosignalLogo} alt="Cosignal" /></div><span>Cosignal</span></div>
                </div>
                <h1 id="cosignal-consent-title" className="text-xl font-semibold">授权登录 Cosignal</h1>
                <div className="cosignal-consent-account" onError={() => setFailedAvatar(user?.avatarUrl)}>
                    <Avatar key={user?.avatarUrl || user?.userId} size={40} src={user?.avatarUrl && user.avatarUrl !== failedAvatar ? user.avatarUrl : undefined} name={user?.username || user?.user_key} rounded />
                    <div className="cosignal-consent-account-details"><p>当前账号</p><p>{user?.username || user?.user_key}</p></div>
                </div>
                <p className="cosignal-consent-description">使用当前账号登录，权限与 Codrive 保持一致。</p>
                <div className="cosignal-consent-permissions">
                    {pending ? <ul>{pending.scope.split(' ').map((scope) => <li key={scope}><IconCheck size={16} stroke={1.5} aria-hidden="true" /><span>{scopeLabels[scope] ?? scope}</span></li>)}</ul> : !error && <p role="status">正在读取授权请求…</p>}
                    {error && <p role="alert">{error}</p>}
                </div>
                <div className="cosignal-consent-actions">
                    <Button disabled={!pending || submitting} onClick={() => void consent(false)}>取消</Button>
                    <Button disabled={!pending || submitting} onClick={() => void consent(true)}>{submitting ? '正在处理…' : '同意并继续'}</Button>
                </div>
                <footer className="cosignal-consent-footer text-sm">
                    <p>完成后请返回 Cosignal，以应用内的登录结果为准。</p>
                </footer>
            </section>
        </main>
    );
}

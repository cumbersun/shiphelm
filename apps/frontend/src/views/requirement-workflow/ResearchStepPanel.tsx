/** External application entry for competitive research; never creates an AI conversation. @owner Codrive */
import { useEffect, useRef, useState } from 'react';
import { IconExternalLink, IconDownload, IconInfoCircle, IconCircleCheck } from '@/ui/icons';
import { showNotification } from '@gate/gate-ui';
import { InlineLoading } from '@/ui/InlineLoading';
import './researchStepPanel.css';
import { request } from '@/utils/request';
import { researchAppConfigURL, validateResearchAppConfig, researchLaunchTarget, type ResearchAppConfig } from './researchAppConfig';
import type { StepDetail } from './runtimeApi';

interface Launch { appConfig: ResearchAppConfig; launchId: string; launchUrl: string; expiresAt: string; downloadPageUrl?: string }
export function ResearchStepPanel({ detail, url, editable, refetch }: { detail: StepDetail; url: string; editable: boolean; refetch: () => Promise<void> }) {
    const [appConfig, setAppConfig] = useState<ResearchAppConfig>();
    const [configError, setConfigError] = useState(false);
    const [configRevision, setConfigRevision] = useState(0);
    const appName = appConfig?.name || '调研应用';
    useEffect(() => {
        let active = true; setConfigError(false); setAppConfig(undefined);
        void request.get<ResearchAppConfig>(researchAppConfigURL, { skipErrorToast: true }).then(({ data }) => {
            const config = validateResearchAppConfig(data); if (active) setAppConfig(config);
        }).catch(() => { if (active) setConfigError(true); });
        return () => { active = false; };
    }, [configRevision]);
    const refetchRef = useRef(refetch);
    useEffect(() => { refetchRef.current = refetch; }, [refetch]);
    const [launch, setLaunch] = useState<Launch>();
    const [state, setState] = useState<'idle' | 'waiting' | 'help' | 'connected'>('idle');
    const [busy, setBusy] = useState(false);
    const [attempted, setAttempted] = useState(false);
    const download = (import.meta.env?.VITE_API_BASE_URL ?? '').replace(/\/$/, '') + '/api/cosignal/releases/download';
    useEffect(() => {
        if (!launch) return;
        let active = true;
        let failureNotified = false;
        let inFlight = false;
        const poll = async () => {
            if (!active || inFlight) return;
            inFlight = true;
            try {
                const { data } = await request.get<{ status: string }>(`${url}/research-launches/${launch.launchId}`, { skipErrorToast: true });
                if (!active) return;
                failureNotified = false;
                if (data.status === 'redeemed') { setState('connected'); setLaunch(undefined); void refetchRef.current().catch(() => {}); }
                else if (data.status === 'expired') { setState('idle'); setLaunch(undefined); showNotification({ type: 'warning', message: '打开请求已过期，请重新打开。' }); }
            } catch { if (active && !failureNotified) { failureNotified = true; showNotification({ type: 'warning', message: '暂时无法确认应用是否打开，请稍后重试。' }); } } finally { inFlight = false; }
        };
        const timer = window.setInterval(() => void poll(), 2500);
        const onFocus = () => void poll();
        window.addEventListener('focus', onFocus);
        return () => { active = false; window.clearInterval(timer); window.removeEventListener('focus', onFocus); };
    }, [launch, url]);
    useEffect(() => {
        if (!launch) return;
        // A timeout means no connection confirmation, not proof that the app is missing.
        const timer = window.setTimeout(() => setState(current => current === 'waiting' ? 'help' : current), 8000);
        return () => window.clearTimeout(timer);
    }, [launch]);
    async function open() {
        if (!appConfig) return;
        setBusy(true); setAttempted(true); setState('idle'); setLaunch(undefined);
        let data: Launch;
        let target: URL;
        try {
            const response = await request.post<Launch>(`${url}/research-launches`, { expectedInputRevision: detail.step.inputRevision }, { skipErrorToast: true });
            data = response.data;
            target = researchLaunchTarget(data.launchUrl, appConfig, data.appConfig);
        } catch {
            showNotification({ type: 'error', message: `获取 ${appName} 启动信息失败，请稍后重试。` });
            setBusy(false);
            return;
        }
        const launchedAppName = appConfig.name;
        setLaunch(data);
        setState('waiting');
        try {
            if (window.aicpDesktop?.openExternal) {
                const result = await window.aicpDesktop.openExternal(target.href);
                if (!result.ok) throw Error('launch failed');
            } else window.location.assign(target.href);
        } catch {
            setState(current => current === 'connected' ? current : 'help');
            showNotification({ type: 'error', message: `未能打开 ${launchedAppName}，请重试或在应用中查看提示。` });
        } finally { setBusy(false); }
    }
    const connected = state === 'connected';
    const needsHelp = state === 'help';
    const statusTitle = !editable ? '当前节点不可执行' : connected ? `打开请求已确认` : needsHelp ? `尚未收到 ${appName} 确认` : `等待 ${appName} 确认`;
    const statusDescription = !editable ? '' : connected ? `请在 ${appName} 中继续调研。` : needsHelp
        ? '若应用已打开，请查看应用内的任务或登录提示；此页面会继续等待确认。'
        : '请在浏览器提示中允许打开应用；已打开时请稍候。';
    return <section className="wf-research-entry" aria-label={`${appName} 调研入口`}>
        <img className="wf-research-app-icon" src="/cosignal-icon.png" alt={appName} width={64} height={64} />
        <h2>在 {appName} 中开始调研</h2>
        {configError && <div role="alert">应用环境配置未就绪，请检查后端配置。<button type="button" onClick={() => setConfigRevision(value => value + 1)}>重新加载配置</button></div>}
        <div className="wf-research-actions">
            <button type="button" className="wf-research-button wf-research-open" disabled={!editable || busy || !appConfig} onClick={() => void open()}>
                {busy ? <InlineLoading size={16} /> : <IconExternalLink size={16} aria-hidden="true" />}
                {busy ? '正在打开…' : attempted ? '重新打开' : `打开 ${appName}`}
            </button>
            <a className="wf-research-button wf-research-download" href={download} target="_blank" rel="noopener noreferrer"><IconDownload size={16} aria-hidden="true" />下载 {appName}</a>
        </div>
        {editable && !attempted && !busy && state === 'idle' && <p className="wf-research-install-hint">首次使用？请下载并安装到「应用程序」，启动一次后再点击打开。</p>}
        {(!editable || (!busy && state !== 'idle')) && <div className="wf-research-status" data-tone={connected ? 'success' : 'neutral'} role="status" aria-live="polite">
            <span className="wf-research-status-icon" aria-hidden="true">{connected ? <IconCircleCheck size={18} /> : <IconInfoCircle size={18} />}</span>
            <div><strong>{statusTitle}</strong>{statusDescription && <p>{statusDescription}</p>}</div>
        </div>}
        <p className="wf-research-footer">回传后，请在右侧确认产物以继续流程</p>
    </section>;
}

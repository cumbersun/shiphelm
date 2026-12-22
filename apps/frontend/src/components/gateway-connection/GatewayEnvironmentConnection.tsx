import { Button } from '@gate/gate-ui';
import { InlineLoading } from '@/ui';
import { useGatewayEnvironment } from './useGatewayEnvironment';

type Control = ReturnType<typeof useGatewayEnvironment>;
const stages: Record<string, string> = {
    preparing: '正在检查授权条件和运行任务…', binding: '正在验证并保存当前账号的连接…', stopping: '正在停止本机服务…',
    configuring: '正在保存授权连接配置…', restarting: '正在重新启动本机服务…', verifying_environment: '正在验证授权连接…', restoring_environment: '正在恢复之前的连接…',
};
export function GatewayEnvironmentConnection({ control, timedOut = false, showRetry = true, onRetry, onUpdate, resume = false }: { onUpdate?: () => void; resume?: boolean; control: Control; timedOut?: boolean; showRetry?: boolean; onRetry?: () => void }) {
    const { target, busy, error, job, verified } = control;
    if (!target) return null;
    return <section aria-label="授权连接">
        <p className="gateway-caption">点击下方的「授权连接」，授权 Codrive 使用本地 AI 工具执行任务。</p>
        {busy && timedOut ? <><p role="status" className="gateway-notice">连接尚未恢复，请检查本机服务和网络。无需重复授权。</p>{showRetry && <Button type="secondary" size="xxs" onClick={onRetry}>重新检测</Button>}</> : busy ? <p role="status" className="gateway-check-feedback">
            <InlineLoading size={16} />
            <span>{job?.status === 'success' ? '正在确认平台账号连接…' : stages[job?.stage ?? 'preparing'] ?? '正在连接…'}</span>
        </p>
            : verified ? <p role="status">授权连接成功，Codrive 已可使用本机工具。</p>
                : control.upgradeRequired ? <>
                    <p role="alert" className="gateway-notice">需先更新本机服务才能连接{target.name}。{control.version && `当前版本 ${control.version}。`}{control.updateUnavailable ? '目标环境发布的版本不满足连接要求，请联系管理员检查版本配置和安装包。' : '更新后重新检测，再继续切换环境。'}</p>
                    <div className="gateway-connection-actions"><Button type="primary" size="xxs" disabled={!onUpdate || control.updateUnavailable} onClick={onUpdate}>更新本机服务</Button></div>
                </> : <div className="gateway-authorization-actions"><Button type="primary" size="sm" disabled={!control.canConnect} onClick={() => { onRetry?.(); void control.connect(); }}>{resume ? `继续切换到${target.name}` : '授权连接'}</Button></div>}
        {error && <p role="alert" className="gateway-notice">{error}</p>}
        {job?.status === 'failed' && !control.upgradeRequired && job.error !== '当前 Gateway 不兼容目标环境，请先更新本机服务' && <p role="alert" className="gateway-notice">{job.error || '连接未完成，请重试。'}</p>}
    </section>;
}
export function GatewayEnvironmentNotice({ onOpen }: { onOpen: () => void }) {
    const control = useGatewayEnvironment();
    return <GatewayEnvironmentNoticeView control={control} onOpen={onOpen} />;
}
export function GatewayEnvironmentNoticeView({ control, onOpen, inline = false }: { control: Control; onOpen: () => void; inline?: boolean }) {
    if (!control.mismatch || !control.binding) return null;
    return <div className={`gateway-notice gateway-environment-notice${inline ? ' gateway-environment-notice-inline' : ''}`} role="status"><span>请授权 Codrive 使用本机工具执行任务。</span><Button className="gateway-environment-notice-action" type="primary" size="xxs" onClick={onOpen}>授权连接</Button></div>;
}

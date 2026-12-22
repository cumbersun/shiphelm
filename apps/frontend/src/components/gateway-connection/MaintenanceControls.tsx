import { Button } from '@gate/gate-ui';
import { InlineLoading } from '@/ui';
import { maintenanceStageText, useGatewayMaintenance } from './useGatewayMaintenance';
type Controller = ReturnType<typeof useGatewayMaintenance>;
export function MaintenanceProgress({ control, actions }: { control: Controller; actions: string[] }) {
    const job = control.feedbackJob && actions.includes(control.feedbackJob.action) ? control.feedbackJob : undefined;
    const stopping = control.disconnected && job?.action === 'stop';
    const successText = job?.action === 'update' ? (job.version ? `已更新到 ${job.version}，本机启动验证通过。` : '更新完成，本机启动验证通过。')
        : job?.action === 'bind' ? '账号连接已保存。'
        : job?.action === 'restart' ? '本机服务已重启。'
        : job?.action === 'stop' ? '本机服务已停止。'
        : job?.action === 'autostart' ? (control.state?.autostart ? '已开启登录电脑后自动启动。' : '已关闭登录电脑后自动启动。')
        : job?.action === 'cancel' ? '已取消等待。' : '';
    return <div aria-live="polite">
        {job?.status === 'running' && <div className="gateway-notice" role="status">
            {!stopping && <InlineLoading size={14} />}{stopping ? '本机连接已断开。重新使用时，可从客户端启动，或运行启动命令。' : control.disconnected ? '服务正在切换，等待重新连接…' : maintenanceStageText[job.stage] || '正在处理…'}
            {job.stage === 'waiting' && !control.disconnected && <Button type="secondary" size="xxs" onClick={() => void control.act('cancel')}>取消等待</Button>}
        </div>}
        {job?.status === 'failed' && <p className="gateway-notice" role="alert">{job.error || '操作未完成，请重试。'}</p>}
        {job?.status === 'success' && successText && <p className="gateway-caption" role="status">{successText}</p>}
        {control.error && <p className="gateway-notice" role="alert">{control.error}</p>}
    </div>;
}
export function AutostartControl({ control }: { control: Controller }) {
    if (!control.state?.autostart_supported) return null;
    return <label className="gateway-tool-row"><span><strong>登录电脑后自动启动</strong><small>客户端和网页共用本机连接，关闭窗口不会停止任务</small></span><input type="checkbox" aria-label="登录电脑后自动启动" checked={control.state.autostart} disabled={control.busy} onChange={e => void control.act('autostart', e.target.checked)} /></label>;
}

import { showNotification } from '@gate/gate-ui';
import type { ActivityCollabStatus } from '@/api/activityApi';

export function showActivityCollabPublishFeedback(status?: ActivityCollabStatus) {
    if (status?.failure === 'targets_changed') {
        showNotification({ type: 'warning', message: '已发布，协作群已变更，请刷新后手动同步' });
    } else if (status?.failure || status?.targets.some((target) => target.state === 'failed')) {
        showNotification({ type: 'warning', message: '已发布，群消息同步失败，可在动态中重试' });
    } else if (status?.targets.some((target) => target.state === 'unknown')) {
        showNotification({ type: 'warning', message: '已发布，群消息同步结果待核对' });
    }
}

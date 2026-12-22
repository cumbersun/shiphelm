import { useQuery } from '@tanstack/react-query';
import { Navigate, useSearchParams } from 'react-router-dom';
import { Alert, Button } from '@gate/gate-ui';
import { ConcentricRing } from '@/ui/ConcentricRing';
import { request } from '@/utils/request';
import { CreateRequirementPage } from './CreateRequirementPage';
import type { CreateRequirementInitialValues } from './requirementCopyModel';

interface MonitorPrefill extends CreateRequirementInitialValues {
    existingRequirementId?: string;
}

export function RequirementCreateEntry() {
    const [params] = useSearchParams();
    const deliveryId = params.get('competitorDeliveryId');
    const itemId = params.get('competitorItemId');
    const hasSource = deliveryId !== null || itemId !== null;
    const sourceKey = `${deliveryId ?? ''}:${itemId ?? ''}`;
    const prefill = useQuery({
        queryKey: ['competitor-monitor', 'prefill', deliveryId, itemId],
        enabled: Boolean(deliveryId && itemId),
        retry: false,
        queryFn: async () => {
            const { data } = await request.get<MonitorPrefill>(
                `/api/competitor-monitor/prefill/${encodeURIComponent(deliveryId!)}/${encodeURIComponent(itemId!)}`,
                { skipErrorToast: true },
            );
            return data;
        },
    });
    if (!hasSource) return <CreateRequirementPage />;
    if (!deliveryId || !itemId || prefill.isError) {
        return <Alert type="error" title="无法加载监控内容">
            来源链接不完整、已失效，或你没有当前空间的创建权限。
            {deliveryId && itemId && <Button onClick={() => void prefill.refetch()}>重试</Button>}
        </Alert>;
    }
    if (!prefill.data) return <div role="status" aria-label="正在加载监控内容"><ConcentricRing /></div>;
    if (prefill.data.existingRequirementId) {
        return <Navigate replace to={`/requirements/${encodeURIComponent(prefill.data.existingRequirementId)}`} />;
    }
    return <CreateRequirementPage key={sourceKey} spaceId={prefill.data.spaceId}
        initialValues={prefill.data} competitorMonitorSource={{ deliveryId, itemId }} />;
}

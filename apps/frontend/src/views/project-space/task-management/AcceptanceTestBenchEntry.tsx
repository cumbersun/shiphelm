import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { getAcceptanceManagementCapabilities } from '@/api/productAcceptanceReviewApi';
import { AcceptanceTestBench } from './AcceptanceTestBench';
import { AcceptanceRunRecoveryEntry } from './AcceptanceRunRecoveryEntry';

export function AcceptanceTestBenchEntry({userId, enabled = true}: {userId: string; enabled?: boolean}) {
    const [open, setOpen] = useState(false);
    const capabilities = useQuery({
        queryKey: ['acceptance-management', userId, 'capabilities'],
        queryFn: ({signal}) => getAcceptanceManagementCapabilities(signal),
        enabled: enabled && Boolean(userId),
        refetchOnWindowFocus: true,
        retry: false,
    });
    const ready = enabled && Boolean(userId) && capabilities.isFetchedAfterMount && capabilities.isSuccess;
    const canTest = ready && capabilities.data?.canTest === true;
    const canRecover = ready && capabilities.data?.canRecoverRuns === true;
    useEffect(() => { setOpen(false); }, [userId, canTest]);
    if (!canTest && !canRecover) return null;
    return <>
        {canRecover && <AcceptanceRunRecoveryEntry key={userId} userId={userId} onForbidden={() => void capabilities.refetch()} />}
        {canTest && <>
            <Button size="xs" onClick={() => setOpen(true)}>验收测试台</Button>
            <Dialog open={open} onOpenChange={setOpen}>
                <Dialog.Content title="产品验收复核测试台" type="lg" zIndex={1400} styles={{content: {width: 'min(1200px, calc(100vw - 32px))', maxWidth: 'min(1200px, calc(100vw - 32px))'}}}>
                    {open && <AcceptanceTestBench key={userId} userId={userId} onForbidden={() => { setOpen(false); void capabilities.refetch(); }} />}
                </Dialog.Content>
            </Dialog>
        </>}
    </>;
}

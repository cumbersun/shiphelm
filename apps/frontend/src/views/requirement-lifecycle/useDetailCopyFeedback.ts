import { useEffect, useRef, useState } from 'react';
import { showNotification } from '@gate/gate-ui';

export function useDetailCopyFeedback(ownerKey: string) {
    const [copied, setCopied] = useState(false);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const request = useRef(0);

    useEffect(() => {
        setCopied(false);
        return () => {
            request.current += 1;
            clearTimeout(timer.current);
        };
    }, [ownerKey]);

    const copyWithFeedback = async (copy: () => Promise<boolean>) => {
        const requestId = ++request.current;
        const ok = await copy().catch(() => false);
        if (requestId !== request.current) return;
        clearTimeout(timer.current);
        setCopied(ok);
        if (ok) {
            timer.current = setTimeout(() => setCopied(false), 2000);
        } else {
            showNotification({ type: 'error', message: '复制失败' });
        }
    };

    return { copied, copyWithFeedback };
}

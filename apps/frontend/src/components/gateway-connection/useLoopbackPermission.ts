import { useEffect, useRef, useState } from 'react';

async function queryLoopbackPermission() {
    // Chrome split the original permission into local-network and loopback-network.
    for (const name of ['loopback-network', 'local-network-access']) {
        try {
            return await navigator.permissions.query({ name: name as PermissionName });
        } catch (error) {
            if (!(error instanceof TypeError)) return;
        }
    }
}

export function useLoopbackPermission(gatewayUrl: string, onGranted?: () => void) {
    const [permission, setPermission] = useState<PermissionState>();
    const recheck = useRef(onGranted);
    recheck.current = onGranted;
    useEffect(() => {
        setPermission(undefined);
        let host: string;
        try {
            host = new URL(gatewayUrl).hostname;
        } catch {
            return;
        }
        if (!navigator.permissions?.query || !/^(?:localhost|.*\.localhost|127(?:\.\d+){3}|\[::1\])$/i.test(host)) return;

        let disposed = false;
        let status: PermissionStatus | undefined;
        const changed = () => {
            if (!status) return;
            setPermission(status.state);
            if (status.state === 'granted') recheck.current?.();
        };
        void queryLoopbackPermission().then(result => {
            if (disposed || !result) return;
            status = result;
            setPermission(result.state);
            result.addEventListener('change', changed);
        });
        return () => {
            disposed = true;
            status?.removeEventListener('change', changed);
        };
    }, [gatewayUrl]);
    return permission;
}

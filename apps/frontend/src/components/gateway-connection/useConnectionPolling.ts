import { useEffect, useRef, useState } from 'react';

const POLL_INTERVAL_MS = 5000;
const CHECK_WINDOW_MS = 60_000;

/** The dialog owns one bounded verification window. Copying or retrying renews it,
 * but a transient service restart must not renew it indefinitely. */
export function useConnectionPolling({ active, busy, onPoll }: {
    active: boolean;
    busy: boolean;
    onPoll: () => void | Promise<unknown>;
}) {
    const latest = useRef({ busy, onPoll });
    latest.current = { busy, onPoll };
    const [attempt, setAttempt] = useState(0);
    const [timedOut, setTimedOut] = useState(false);
    const pending = useRef(false);
    useEffect(() => {
        setTimedOut(false);
        if (!active) return;
        let stopped = false;
        const deadline = Date.now() + CHECK_WINDOW_MS;
        const timer = window.setInterval(() => {
            if (Date.now() >= deadline) {
                setTimedOut(true);
                window.clearInterval(timer);
                return;
            }
            if (pending.current || latest.current.busy) return;
            pending.current = true;
            void Promise.resolve().then(() => {
                if (!stopped) return latest.current.onPoll();
            }).catch(() => {}).finally(() => { pending.current = false; });
        }, POLL_INTERVAL_MS);
        return () => { stopped = true; window.clearInterval(timer); };
    }, [active, attempt]);
    return { timedOut, restart: () => { setTimedOut(false); setAttempt(value => value + 1); } };
}

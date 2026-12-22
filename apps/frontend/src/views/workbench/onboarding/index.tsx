import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLocation, useNavigate } from 'react-router-dom';
import { request } from '@/utils/request';
import { WorkbenchOnboardingContext } from './hooks/useWorkbenchOnboarding';
import { TourOverlay } from './components/TourOverlay';
import { WORKBENCH_TOUR_STEPS } from './constant';

interface Completion { version: number; completed: boolean }
const version = 1;
const endpoint = '/api/user/workbench-onboarding';
function readCompleted(key: string) {
    try { return localStorage.getItem(key) === 'true'; } catch { return false; }
}
export function WorkbenchOnboardingProvider({ userId, enabled, children }: { userId?: string; enabled: boolean; children: ReactNode }) {
    const navigate = useNavigate();
    const location = useLocation();
    const client = useQueryClient();
    const key = ['workbench-onboarding', version, userId];
    const storageKey = `workbench:onboarding:v${version}:${userId}`;
    const [cached, setCached] = useState(() => readCompleted(storageKey));
    const [step, setStep] = useState(0);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    const inFlight = useRef(false);
    const started = useRef(false);
    const origin = useRef(location.pathname + location.search + location.hash);
    const originKey = `workbench:onboarding-origin:v${version}:${userId}`;
    const completion = useQuery({ queryKey: key, enabled: enabled && !!userId && !cached,
        queryFn: async ({ signal }) => {
            const data = (await request.get<Completion>(endpoint, { skipErrorToast: true, signal })).data;
            if (data.version !== version) throw new Error('引导版本不匹配，请刷新页面');
            try { localStorage.setItem(storageKey, String(data.completed)); } catch { /* Backend remains authoritative when storage is unavailable. */ }
            return data;
        },
        staleTime: 0, retry: false, refetchOnWindowFocus: 'always' });
    const active = enabled && !!userId && !cached && completion.data?.completed === false;
    useEffect(() => {
        function sync(event: StorageEvent) { if (event.key === storageKey && event.newValue === 'true') setCached(true); }
        window.addEventListener('storage', sync);
        return () => window.removeEventListener('storage', sync);
    }, [storageKey]);
    useEffect(() => {
        if (completion.data?.completed) setCached(true);
    }, [completion.data?.completed]);
    useEffect(() => {
        if (!active || !completion.data) return;
        if (!started.current) {
            started.current = true;
            try {
                origin.current = sessionStorage.getItem(originKey) || origin.current;
                sessionStorage.setItem(originKey, origin.current);
            } catch { /* Route recovery remains available in memory. */ }
        }
        if (step >= 1 && step <= 6 && (location.pathname !== '/' || location.search || location.hash)) navigate('/', { replace: true });
        if (step === 7 && location.pathname !== '/notifications') navigate('/notifications', { replace: true });
    }, [active, step, completion.data, location.pathname, location.search, location.hash, navigate, originKey]);
    useEffect(() => {
        if (active || !started.current) return;
        started.current = false;
        try { sessionStorage.removeItem(originKey); } catch { /* No storage is required for completion. */ }
        if (origin.current !== '/') navigate(origin.current, { replace: true });
    }, [active, navigate, originKey]);
    async function advance() {
        if (inFlight.current) return;
        if (!completion.data) { await completion.refetch(); return; }
        if (step < 7) { setError(''); setStep(step + 1); return; }
        inFlight.current = true; setSaving(true); setError('');
        try {
            await client.cancelQueries({ queryKey: key });
            const data = (await request.put<Completion>(endpoint, {}, { skipErrorToast: true })).data;
            if (!data.completed || data.version !== version) throw new Error('completion not saved');
            try { localStorage.setItem(storageKey, 'true'); } catch { /* Successful backend save is sufficient. */ }
            client.setQueryData(key, data);
            setCached(true);
        } catch { setError('暂时无法保存引导，请重试。'); }
        finally { inFlight.current = false; setSaving(false); }
    }
    return <WorkbenchOnboardingContext.Provider value={{ step: active && completion.data ? step : null }}>
        {children}
        {active && <TourOverlay step={step} definition={WORKBENCH_TOUR_STEPS[step]} saving={saving}
            loading={!completion.data && !completion.isError} error={error || (completion.isError && !completion.data ? '暂时无法读取引导，请重试。' : '')}
            onPrevious={() => { setError(''); setStep(value => Math.max(0, value - 1)); }} onNext={() => void advance()} />}
    </WorkbenchOnboardingContext.Provider>;
}

import { lazy, Suspense, useMemo } from 'react';
import { Navigate, Route, Routes, useLocation, useSearchParams } from 'react-router-dom';
import { useSession } from '@/app/session';
import { ForbiddenState } from '@/components/states';
import { useResource } from '@/lib/useResource';
import { ErrorState, PageSkeleton } from '@/components/states';
import { createHarnessClient } from './api';
import { ExpertList } from './list';
import { ExpertEditor } from './editor';
import { HarnessNavigation } from './navigation';
import { ExpertImport } from './imports';
import { ExpertAccess } from './access';
import { SystemMcps } from './mcps';

const ConversationPage = lazy(() => import('./conversation/page').then(module => ({default: module.ConversationPage})));
const SkillsPage = lazy(() => import('./skills/page').then(module => ({default: module.SkillsPage})));

export default function Harness() {
    const {pathname, search, hash} = useLocation();
    if ((pathname === '/harness' || pathname === '/harness/') && hash) {
        // The legacy page stored only panel names in its URL, not a selected
        // expert/version. Keep that boundary: unmatched panels return to the list.
        const panels: Record<string, string> = {'#trial-panel':'/trial', '#skills-panel':'/skills', '#mcp-panel':'/mcps', '#access-panel':'/access'};
        const panel = panels[hash] ?? '';
        return <Navigate replace to={`/harness${panel}${search}`} />;
    }
    return <HarnessPages />;
}

function HarnessPages() {
    const [params] = useSearchParams();
    const trialOnly = useSession().me.harnessRole === 'viewer';
    const client = useMemo(createHarnessClient, []);
    const session = useResource(() => client.open(), 'harness-session');
    const catalog = useResource(async () => { await client.open(); return client.catalog(); }, 'harness-catalog');
    if (!session.data || !catalog.data) {
        const error = session.error ?? catalog.error;
        return error ? <ErrorState message={error.message} onRetry={() => { void session.refresh(); void catalog.refresh(); }} /> : <PageSkeleton variant="table" />;
    }
    const {identity,config} = session.data;
    const pages = <Routes>
        <Route index element={trialOnly ? <Navigate replace to={`trial?${params}`}/> : <ExpertList client={client} catalog={catalog.data} identity={identity} config={config} loading={catalog.loading} error={catalog.error} refresh={catalog.refresh} />} />
        <Route path="trial" element={<Suspense fallback={<PageSkeleton variant="detail"/>}><ConversationPage client={client} catalog={catalog.data} identity={session.data.identity} enabled={session.data.config.trialEnabled === true} trialOnly={trialOnly} /></Suspense>} />
        <Route path="experts/:expert" element={trialOnly ? <ForbiddenState/> : <ExpertEditor client={client} catalog={catalog.data} identity={session.data.identity} config={session.data.config} refresh={catalog.refresh} />} />
        <Route path="imports" element={trialOnly || identity.role === 'viewer' || !config.importEnabled ? <ForbiddenState/> : <ExpertImport client={client} catalog={catalog.data} identity={identity} refresh={catalog.refresh}/>}/>
        <Route path="access" element={trialOnly ? <ForbiddenState/> : <ExpertAccess client={client} catalog={catalog.data} identity={identity} refresh={catalog.refresh}/>}/>
        <Route path="mcps" element={trialOnly || identity.role === 'viewer' || !config.systemMcpsEnabled ? <ForbiddenState/> : <SystemMcps client={client}/>}/>
        <Route path="skills" element={trialOnly || !config.skillsEnabled ? <ForbiddenState/> : <Suspense fallback={<PageSkeleton variant="detail"/>}><SkillsPage client={client} catalog={catalog.data} identity={identity} refresh={catalog.refresh}/></Suspense>}/>
        <Route path="*" element={<ErrorState message="管理页面不存在，请从专家列表重新进入。" />} />
    </Routes>;
    return trialOnly ? pages : <HarnessNavigation identity={identity} config={config}>{pages}</HarnessNavigation>;
}

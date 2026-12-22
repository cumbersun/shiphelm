import { Navigate } from 'react-router-dom';
import { useSession } from '@/app/session';
import { visibleModules } from '@/modules/registry';
import { PageHeader } from '@/components/layout/PageHeader';

export default function ConsoleEntry() {
    const { me } = useSession();
    const modules = visibleModules(me);
    const first = modules.find(module => !module.planned) ?? modules[0];
    if (first) return <Navigate to={first.path} replace />;
    return <>
        <PageHeader title="尚未分配业务模块" />
        <p className="muted-text text-body">请联系后台管理员分配模块权限。</p>
    </>;
}

import frameStyles from './project-space/ProjectSpaceManagementRenewal.module.css';
import { PageHeader } from '@/ui/PageHeader';

export function CreativeEmptyPage({ title }: { title: string }) {
    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.page} project-space-renewal-page`}>
            <div className={frameStyles.surface}>
                <PageHeader title={title} showIcon={false} variant="management" className={frameStyles.header} />
                <div className={frameStyles.body} />
            </div>
        </div>
    );
}

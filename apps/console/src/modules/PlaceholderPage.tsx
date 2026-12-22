import { Link } from 'react-router-dom';
import { IconArrowLeft, IconBarrierBlock } from '@/components/ui/icons';
import { allModules } from './registry';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
export function PlaceholderPage({
    module,
}: {
    module: (typeof allModules)[number];
}) {
    return (
        <>
            <PageHeader title={module.title} description={module.description} />
            <div className="flex min-h-[380px] flex-col items-center justify-center gap-5 rounded-xl bg-sidebar/50 px-6 text-center">
                <span className="rounded-2xl bg-muted p-5">
                    <IconBarrierBlock className="icon-display" />
                </span>
                <h2 className="text-title font-semibold">
                    功能建设中
                </h2>
                <p className="muted-text max-w-md text-reading">
                    此模块暂未开放。
                </p>
                <Button variant="secondary" asChild>
                    <Link to="/">
                        <IconArrowLeft />
                        返回后台首页
                    </Link>
                </Button>
            </div>
        </>
    );
}

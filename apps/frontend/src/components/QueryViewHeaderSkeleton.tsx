import { Skeleton } from '@gate/gate-ui';
import { PageHeader } from '@/ui/PageHeader';

export const QUERY_VIEW_HEADER_ICON_CLASS_NAME = '!size-6 !rounded !p-1 !bg-[var(--color-bg-secondary)] !text-[var(--color-text-text-primary)]';

/** 路由和数据加载共用正式标题的几何布局，避免标题就绪时横向跳动；返回按钮和视图图标同样以骨架占位。 */
export function QueryViewHeaderSkeleton({ className }: { className?: string }) {
    return (
        <PageHeader
            variant="management"
            className={className}
            showIcon={false}
            titleClassName="inline-flex h-[26px] items-center"
            leading={(
                <>
                    <span aria-hidden="true" className="inline-flex size-8 shrink-0 items-center justify-center">
                        <Skeleton w={16} h={16} radius={4} />
                    </span>
                    <span aria-hidden="true" className="inline-flex size-6 shrink-0">
                        <Skeleton w={24} h={24} radius={4} />
                    </span>
                </>
            )}
            title={(
                <span role="status" aria-label="正在加载视图" className="inline-flex h-[26px] items-center">
                    <Skeleton w={120} h={20} />
                </span>
            )}
        />
    );
}

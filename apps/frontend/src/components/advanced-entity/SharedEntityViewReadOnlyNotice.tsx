import { Alert } from '@gate/gate-ui';
import { isReadOnlySharedEntityView } from './advancedEntityModel';
import type { EntityView } from './advancedEntityTypes';

type SharedEntityViewReadOnlyNoticeProps = {
    view?: EntityView;
    currentUserId?: string;
};

export function SharedEntityViewReadOnlyNotice({
    view,
    currentUserId,
}: SharedEntityViewReadOnlyNoticeProps) {
    if (!view || !isReadOnlySharedEntityView(view, currentUserId)) return null;

    const owner = view.ownerName?.trim() || '其他成员';
    return (
        <Alert
            type="info"
            title="只读视图"
            className="rounded-[8px]"
        >
            {`“${view.name}”由 ${owner} 分享给你，当前仅可查看，无法保存修改。`}
        </Alert>
    );
}

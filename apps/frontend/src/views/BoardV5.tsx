import { DetailPageFrame } from '@/ui/DetailPageFrame';
import { useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { BoardPageV5 } from '@/views/requirement-lifecycle/BoardPageV5';
import { buildRequirementDetailFullPagePath } from '@/views/requirement-lifecycle/requirementDetailPreview';

/** 需求详情 V5：复用 requirement-lifecycle 业务逻辑，仅替换详情 UI 壳层。 */
export default function BoardV5() {
    const navigate = useNavigate();
    const handleOpenRequirementPreview = useCallback((requirementId: string) => {
        navigate(buildRequirementDetailFullPagePath(requirementId, { preserveCurrentSearch: true }));
    }, [navigate]);

    return (
        <DetailPageFrame>
            <BoardPageV5 onOpenRequirementPreview={handleOpenRequirementPreview} />
        </DetailPageFrame>
    );
}

import type { ReactNode } from 'react';
import { useLocalStorage } from '@mantine/hooks';
import { IconLayoutGrid, IconList } from '@/ui/icons';
import { DocumentCardsSkeleton, DocumentRowsSkeleton } from '@/ui/ContentSkeletons';
import { RequirementSectionActionButton } from './RequirementSectionActionButton';
import { DetailDocumentList } from './DetailDocumentList';
import './requirementDocumentPreview.css';

export function useDetailDocumentView() {
    const [view, setView] = useLocalStorage<'cards' | 'list'>({
        key: 'codrive.requirement.documents.view',
        defaultValue: 'cards',
        getInitialValueInEffect: false,
    });
    const listView = view === 'list';
    const viewToggle = <RequirementSectionActionButton title={listView ? '切换为卡片' : '切换为列表'}
        onClick={() => setView(listView ? 'cards' : 'list')}>
        {listView ? <IconLayoutGrid size={14} aria-hidden /> : <IconList size={14} aria-hidden />}
    </RequirementSectionActionButton>;
    return { listView, viewToggle };
}

export function DocumentViewSkeleton({ listView }: { listView: boolean }) {
    return listView ? <DocumentRowsSkeleton /> : <DocumentCardsSkeleton />;
}

export function DocumentViewList({ listView, resetKey, children }: { listView: boolean; resetKey: string; children: ReactNode }) {
    return <DetailDocumentList resetKey={resetKey} collapsedCount={listView ? 3 : 4} layout={listView ? 'list' : 'cards'}>
        {children}
    </DetailDocumentList>;
}

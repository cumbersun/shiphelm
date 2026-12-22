import { DetailHeaderTitle } from '@/ui/DetailHeaderTitle';

export function BugDetailTitle({ title, onSave }: {
    title: string;
    onSave: (title: string) => Promise<unknown>;
}) {
    return <DetailHeaderTitle title={title} label=" BUG 标题" onSave={onSave} />;
}

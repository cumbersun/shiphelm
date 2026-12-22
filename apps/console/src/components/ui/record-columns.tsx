import { formatDate } from '@/lib/utils';
import { PersonLabel } from './user-avatar';

export const recordColumns = ['创建时间', '创建用户', '修改时间', '修改用户'];
export const recordWidths = [156, 140, 156, 140];

type Person = { name: string; avatarUrl?: string };
export interface RecordMetadata {
    createdAt?: string | null;
    updatedAt?: string | null;
    createdUser?: Person | string | null;
    updatedUser?: Person | string | null;
}

function author(value: RecordMetadata['createdUser']) {
    const name = typeof value === 'string' ? value : value?.name;
    return name ? <PersonLabel name={name} avatarUrl={typeof value === 'object' ? value?.avatarUrl : undefined} /> : '未记录';
}

export function RecordCells({ record }: { record: RecordMetadata }) {
    return <>
        <td>{record.createdAt ? formatDate(record.createdAt) : '未记录'}</td>
        <td>{author(record.createdUser)}</td>
        <td>{record.updatedAt ? formatDate(record.updatedAt) : '未记录'}</td>
        <td>{author(record.updatedUser)}</td>
    </>;
}

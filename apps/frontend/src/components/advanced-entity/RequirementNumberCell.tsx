import { ListNumberCell } from './ListNumberCell';

export function RequirementNumberCell({ value }: { value?: string }) {
    return <ListNumberCell value={value} entityLabel="需求" />;
}

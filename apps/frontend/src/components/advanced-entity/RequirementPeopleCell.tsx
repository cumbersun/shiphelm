import { ListPeopleCell, type ListPeopleCellProps } from './ListPeopleCell';

/** Names retain the requirement/host detail action; +N opens a read-only member list. */
export function RequirementPeopleCell(props: Pick<ListPeopleCellProps, 'items' | 'roleKey' | 'detailLabel'>) {
    return <ListPeopleCell {...props} readOnly={false} />;
}

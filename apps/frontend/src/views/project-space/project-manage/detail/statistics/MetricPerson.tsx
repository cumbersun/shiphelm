import { Avatar } from '@gate/gate-ui';
import type { PropertyMember } from '@/ui/PropertyMembersList';

export function MetricPerson({ person }: { person: PropertyMember }) {
    return (
        <span className="inline-flex min-w-0 max-w-full items-center gap-1.5 align-middle">
            <Avatar size={20} src={person.avatarUrl || undefined} name={person.label} rounded autoContrast className="shrink-0" alt="" />
            <span className="truncate">{person.label}</span>
        </span>
    );
}

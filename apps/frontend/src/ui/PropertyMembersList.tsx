import { Avatar } from '@gate/gate-ui';
import './propertyDisplay.css';

export interface PropertyMember {
    userId: string;
    label: string;
    avatarUrl?: string | null;
}

/** Shared full-name roster for property and table previews; no editing side effects. */
export function PropertyMembersList({ users, label = '已选人员' }: { users: PropertyMember[]; label?: string }) {
    return <div role="list" aria-label={label} className="property-members-list" tabIndex={0}>
        {users.map(user => <div role="listitem" key={user.userId} className="property-member-row">
            <Avatar size={20} src={user.avatarUrl || null} name={user.label} rounded autoContrast className="shrink-0" alt="">
                {!user.avatarUrl && user.label.slice(0, 1)}
            </Avatar>
            <span>{user.label}</span>
        </div>)}
    </div>;
}

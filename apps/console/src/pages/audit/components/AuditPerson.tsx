import { PersonLabel } from '@/components/ui/user-avatar';
import type { Audit } from '@/lib/types';

export function AuditActor({ audit }: { audit: Audit }) {
    return audit.actorId
        ? <PersonLabel name={audit.actorLabel} avatarUrl={audit.actorAvatarUrl} />
        : <>{audit.actorLabel || '—'}</>;
}

export function AuditTarget({ audit }: { audit: Audit }) {
    return audit.resourceType === 'member' || (!audit.resourceType && audit.action.startsWith('member.'))
        ? <PersonLabel name={audit.targetLabel} avatarUrl={audit.targetAvatarUrl} />
        : <>{audit.targetLabel || '—'}</>;
}

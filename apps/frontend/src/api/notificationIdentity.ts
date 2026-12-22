import type { NotificationGroup } from './notificationsApi';

// Accept cached old IDs, but never put the legacy prefix in an HTTP path.
export function notificationIdentity(id: string, kind?: NotificationGroup['kind']): { id: string; kind?: NotificationGroup['kind'] } {
    const legacy = /^(task_urge|announcement):([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/i.exec(id);
    return legacy ? { id: legacy[2], kind: legacy[1].toLowerCase() as 'task_urge' | 'announcement' } : { id, kind };
}

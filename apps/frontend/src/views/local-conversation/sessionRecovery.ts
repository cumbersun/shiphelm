// Request identities are scoped to account/task/conversation by the caller.
// Keep unresolved identities across navigation; never persist credentials.
export interface RecoveryStorage { getItem(key: string): string | null; setItem(key: string, value: string): void }
type RecordState = { requests: Record<string, string>; pausePending: boolean };
export function createSessionRecovery(key: string | undefined, storage?: RecoveryStorage) {
    if (!key) return undefined;
    const target = () => storage ?? localStorage;
    const read = (): RecordState => {
        const value = JSON.parse(target().getItem(key) || '{}');
        const requests = Object.fromEntries(Object.entries(value.requests ?? {}).filter((entry): entry is [string, string] => typeof entry[1] === 'string'));
        return { requests, pausePending: value.pausePending === true };
    };
    const write = (value: RecordState) => target().setItem(key, JSON.stringify(value));
    return {
        pendingRequestID: (contentKey: string) => read().requests[contentKey],
        requestID(contentKey: string) {
            const value = read();
            if (!Object.prototype.hasOwnProperty.call(value.requests, contentKey)) { value.requests[contentKey] = crypto.randomUUID(); write(value); }
            return value.requests[contentKey];
        },
        confirm(contentKey: string, id: string) {
            const value = read();
            if (value.requests[contentKey] === id) { delete value.requests[contentKey]; write(value); }
        },
        pausePending: () => read().pausePending,
        setPausePending(pausePending: boolean) { const value = read(); write({ ...value, pausePending }); },
    };
}
export type SessionRecovery = NonNullable<ReturnType<typeof createSessionRecovery>>;

import { useState } from 'react';
type AvatarUser = { name: string; accountLabel?: string; avatarUrl?: string };

export function UserAvatar({ user, small = false }: { user: AvatarUser; small?: boolean }) {
    const [failedUrl, setFailedUrl] = useState<string>();
    const url = user.avatarUrl?.trim();
    const label = user.name || user.accountLabel || '?';

    return (
        <span aria-hidden="true" className={`flex shrink-0 items-center justify-center overflow-hidden rounded-full bg-muted font-medium ${small ? 'size-4 text-[length:var(--text-compact-caption)]' : 'size-6 text-caption'}`}>
            {url && url !== failedUrl
                ? <img src={url} alt="" className="size-full object-cover" onError={() => setFailedUrl(url)} />
                : Array.from(label.trim())[0]?.toUpperCase()}
        </span>
    );
}

export function PersonLabel({ name, avatarUrl }: { name: string; avatarUrl?: string }) {
    if (!name) return <>—</>;
    return <span className="inline-flex max-w-full items-center gap-1.5 align-middle" title={name}>
        <UserAvatar small user={{ name, avatarUrl }} /><span className="truncate">{name}</span>
    </span>;
}

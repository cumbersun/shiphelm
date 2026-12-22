import { UserAvatar } from '@/components/ui/user-avatar';
import { RequiredMark } from '@/components/ui/required-mark';
import { ScrollArea } from '@/components/ui/scroll-area';
import * as Popover from '@radix-ui/react-popover';
import { useEffect, useRef, useState, type RefObject } from 'react';
import { api } from '@/lib/api';
import type { User } from '@/lib/types';
import { Button } from '@/components/ui/button';
export function UserPicker({
    value,
    onChange,
    onExisting,
    query,
    onQueryChange,
    inputRef,
    label = '选择已有用户',
    required = false,
    idPrefix = 'user',
    validationMessage,
}: {
    value?: User;
    onChange: (value: User | undefined) => void;
    query: string;
    onQueryChange: (query: string) => void;
    inputRef?: RefObject<HTMLInputElement>;
    onExisting?: (value: User) => void;
    label?: string;
    required?: boolean;
    idPrefix?: string;
    validationMessage?: string;
}) {
    const fallbackInput = useRef<HTMLInputElement>(null);
    const searchInput = inputRef ?? fallbackInput;
    const [resolvedQuery, setResolvedQuery] = useState('');
    const [users, setUsers] = useState<User[]>([]);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(false);
    const [composing, setComposing] = useState(false);
    const [expanded, setExpanded] = useState(false);
    const [active, setActive] = useState(-1);
    const [retry, setRetry] = useState(0);
    useEffect(() => {
        const controller = new AbortController();
        setUsers([]);
        setActive(-1);
        setError('');
        if (!query.trim() || composing) {
            setLoading(false);
            return;
        }
        setLoading(true);
        const timer = setTimeout(() => {
            api.users(query.trim(), controller.signal)
                .then((result) => {
                    if (!controller.signal.aborted) { setUsers(result.items); setResolvedQuery(query); }
                })
                .catch((e) => {
                    if (!controller.signal.aborted) setError(e.message);
                })
                .finally(() => {
                    if (!controller.signal.aborted) setLoading(false);
                });
        }, 250);
        return () => {
            clearTimeout(timer);
            controller.abort();
        };
    }, [query, composing, retry]);
    useEffect(() => {
        if (expanded && active >= 0)
            document
                .getElementById(`${idPrefix}-option-${active}`)
                ?.scrollIntoView({ block: 'nearest' });
    }, [active, expanded, idPrefix]);
    const choose = (user: User) => {
        if (user.membershipStatus && onExisting) onExisting(user);
        else {
            onChange(user);
            onQueryChange('');
        }
        setExpanded(false);
        setActive(-1);
        searchInput.current?.focus();
    };
    const currentUsers = !composing && resolvedQuery === query && !loading ? users : [];
    const showPanel = expanded && !!query.trim() && !composing;
    const showResults = showPanel && currentUsers.length > 0;
    return (
        <Popover.Root open={showPanel} onOpenChange={setExpanded}>
            <div>
                <label className="field-label" htmlFor={`${idPrefix}-search`}>
                    {label}{required && <RequiredMark />}
                </label>
                <Popover.Anchor asChild><input
                    id={`${idPrefix}-search`}
                    ref={searchInput}
                    className="field"
                    value={query}
                    role="combobox" aria-required={required}
                    aria-autocomplete="list"
                    aria-expanded={showPanel}
                    aria-controls={showPanel ? `${idPrefix}-search-results` : undefined}
                    aria-invalid={!!validationMessage || undefined}
                    aria-describedby={[
                        validationMessage ? `${idPrefix}-error` : '',
                        showPanel && error ? `${idPrefix}-search-error` : '',
                    ].filter(Boolean).join(' ') || undefined}
                    aria-activedescendant={
                        showResults && active >= 0
                            ? `${idPrefix}-option-${active}`
                            : undefined
                    }
                    onFocus={() => setExpanded(true)}
                    onCompositionStart={() => setComposing(true)}
                    onCompositionEnd={() => setComposing(false)}
                    onChange={(event) => {
                        onQueryChange(event.target.value);
                        onChange(undefined);
                        setExpanded(true);
                        setActive(-1);
                    }}
                    onKeyDown={(event) => {
                        if (
                            event.nativeEvent.isComposing ||
                            composing ||
                            event.keyCode === 229
                        ) {
                            if (event.key === 'Enter') event.preventDefault();
                            return;
                        }
                        if (event.key === 'Enter') {
                            event.preventDefault();
                        if (showPanel && error) setRetry((previous) => previous + 1);
                        else if (showResults && active >= 0) choose(currentUsers[active]);
                        }
                        if (event.key === 'Escape' && showPanel) {
                            event.preventDefault();
                            event.stopPropagation();
                            setExpanded(false);
                        }
                        if (
                            (event.key === 'ArrowDown' ||
                                event.key === 'ArrowUp') &&
                            currentUsers.length
                        ) {
                            event.preventDefault();
                            setExpanded(true);
                            setActive(
                                event.key === 'ArrowDown'
                                    ? (active + 1) % currentUsers.length
                                    : active <= 0
                                      ? currentUsers.length - 1
                                      : active - 1,
                            );
                        }
                        if (
                            showResults &&
                            (event.key === 'Home' || event.key === 'End')
                        ) {
                            event.preventDefault();
                            setActive(event.key === 'Home' ? 0 : currentUsers.length - 1);
                        }
                    }}
                    placeholder="输入姓名或账号搜索"
                    autoComplete="off"
                /></Popover.Anchor>
                {validationMessage && <p id={`${idPrefix}-error`} role="alert" className="mt-1 text-caption text-destructive">{validationMessage}</p>}
                {value && (
                    <div className="mt-3 flex items-start justify-between gap-2 rounded-md bg-muted p-3 text-body">
                        <UserAvatar small user={value} />
                        <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                            已选择：{value.name || value.accountLabel}
                            <div className="muted-text mt-1 text-caption">
                                {value.accountLabel}
                            </div>
                        </div>
                        <Button
                            type="button"
                            variant="subtle"
                            size="sm"
                            onClick={() => {
                                onChange(undefined);
                                searchInput.current?.focus();
                            }}
                        >
                            清除选择
                        </Button>
                    </div>
                )}
                <Popover.Portal>
                    <Popover.Content sideOffset={4} collisionPadding={8} align="start"
                        className="motion-popup menu-content user-picker-content rounded-md surface-overlay shadow-md"
                        onOpenAutoFocus={(event) => event.preventDefault()}
                        onCloseAutoFocus={(event) => event.preventDefault()}
                        onInteractOutside={(event) => {
                            if (event.target === searchInput.current || event.detail.originalEvent.target === searchInput.current) event.preventDefault();
                        }}
                        onEscapeKeyDown={(event) => {
                            event.preventDefault();
                            setExpanded(false);
                            searchInput.current?.focus();
                        }}>
                    <ScrollArea label="用户搜索结果滚动区" className="user-picker-results">
                        {loading && (
                            <p className="muted-text p-3 text-body" role="status">
                                搜索中…
                            </p>
                        )}
                        {error && (
                            <div id={`${idPrefix}-search-error`} role="alert" className="p-3 text-body text-destructive">
                                {error}。可按 Enter 重试。
                                <Button
                                    type="button"
                                    variant="subtle"
                                    onClick={() => {
                                        setRetry(retry + 1);
                                        setExpanded(true);
                                        searchInput.current?.focus();
                                    }}
                                >
                                    重试
                                </Button>
                            </div>
                        )}
                        {!loading &&
                            !composing &&
                            query.trim() &&
                            !users.length &&
                            !error && (
                                <p role="status" className="muted-text p-3 text-body">
                                    未找到可选用户
                                </p>
                            )}

                        <ul
                            id={`${idPrefix}-search-results`}
                            role="listbox"
                            aria-busy={loading}
                            aria-label="用户搜索结果"
                            className="p-1"
                        >
                            {currentUsers.map((user, index) => (
                                <li
                                    key={user.id}
                                    id={`${idPrefix}-option-${index}`}
                                    role="option"
                                    aria-selected={active === index}
                                    className="flex min-h-[var(--menu-row)] choice-item cursor-pointer items-center justify-between gap-2 rounded px-2 py-1.5 text-ui"
                                    onMouseDown={(event) => event.preventDefault()}
                                    onClick={() => choose(user)}
                                >
                                    <UserAvatar small user={user} />
                                    <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                                        {user.name || user.accountLabel}
                                        <small className="muted-text block text-caption">
                                            {user.accountLabel}
                                        </small>
                                    </span>
                                    {user.membershipStatus && onExisting && (
                                        <span className="muted-text shrink-0 text-caption">
                                            已有记录，编辑权限
                                        </span>
                                    )}
                                </li>
                            ))}
                        </ul>
                    </ScrollArea>
                    </Popover.Content>
                </Popover.Portal>
            </div>
        </Popover.Root>
    );
}

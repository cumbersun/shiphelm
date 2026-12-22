import { DateTimePicker } from '@/components/ui/date-time-picker';
import { IconButton } from '@/components/ui/icon-button';
import { Input } from '@/components/ui/input';
import { IconRefresh, IconStack2 } from '@/components/ui/icons';
import { Collapsible, CollapsibleTrigger, CollapsibleContent, Disclosure } from '@/components/ui/disclosure';
import { IconChevronRight } from '@/components/ui/icons';
import { useEffect, useId, useRef, useState } from 'react';
import { Select } from '@/components/ui/select';
import { Button } from '@/components/ui/button';
import { UserPicker } from '@/components/users/UserPicker';
import { CONSOLE_TIME_ZONE_LABEL, dateInputValue, dateInputToISO } from '@/lib/utils';
import type { User } from '@/lib/types';
import { actionLabels, actionOptions } from '../constant';

function readFields(query: string) {
    const params = new URLSearchParams(query);
    return {
        action: params.get('action') ?? '',
        from: dateInputValue(params.get('from')),
        to: dateInputValue(params.get('to')),
        actorId: params.get('actorId') ?? '',
        resourceId: params.get('resourceId') ?? '',
    };
}
export function AuditFilters({ onApply, initialQuery = '', loading = false, onRefresh }: {
    onApply: (query: string) => void;
    initialQuery?: string;
    loading?: boolean;
    onRefresh?: () => void;
}) {
    const [fields, setFields] = useState(() => readFields(initialQuery));
    const [validated, setValidated] = useState(false);
    const [more, setMore] = useState(!!(fields.actorId || fields.resourceId));
    const [exact, setExact] = useState(!!(fields.actorId || fields.resourceId));
    const [actor, setActor] = useState<User>();
    const [target, setTarget] = useState<User>();
    const [actorQuery, setActorQuery] = useState('');
    const [targetQuery, setTargetQuery] = useState('');
    const pendingFocus = useRef<'actor' | 'target'>();
    useEffect(() => {
        if (more && pendingFocus.current) {
            (pendingFocus.current === 'actor' ? actorInput : targetInput).current?.focus();
            pendingFocus.current = undefined;
        }
    }, [more]);
    const id = useId();
    const actorInput = useRef<HTMLInputElement>(null);
    const targetInput = useRef<HTMLInputElement>(null);
    useEffect(() => {
        const next = readFields(initialQuery);
        setFields(next);
        setActor((previous) => previous?.id === next.actorId ? previous : undefined);
        setTarget((previous) => previous?.id === next.resourceId ? previous : undefined);
        setActorQuery('');
        setTargetQuery('');
        setValidated(false);
        if (next.actorId || next.resourceId) { setMore(true); setExact(true); }
    }, [initialQuery]);
    const invalidRange = !!(fields.from && fields.to && fields.from >= fields.to);
    const dateError = validated && invalidRange;
    const applied = readFields(initialQuery);
    const pending = Object.keys(fields).some((key) => fields[key as keyof typeof fields] !== applied[key as keyof typeof fields]) || !!actorQuery || !!targetQuery;
    const extraCount = Number(!!applied.actorId) + Number(!!applied.resourceId);
    const clear = () => {
        setFields(readFields(''));
        setActor(undefined);
        setTarget(undefined);
        setActorQuery('');
        setTargetQuery('');
        setValidated(false);
        onApply('');
    };
    return (
        <Collapsible open={more} onOpenChange={setMore} asChild>
        <form onKeyDown={(event) => {
            if (event.key === 'Enter' && (event.nativeEvent.isComposing || event.keyCode === 229)) event.preventDefault();
        }} onSubmit={(event) => {
            event.preventDefault();
            if (!pending || loading) return;
            setValidated(true);
            if (invalidRange) { document.getElementById(id + '-to')?.focus(); return; }
            if (actorQuery.trim() || targetQuery.trim()) {
                if (more) (actorQuery.trim() ? actorInput : targetInput).current?.focus();
                else { pendingFocus.current = actorQuery.trim() ? 'actor' : 'target'; setMore(true); }
                return;
            }
            const query = new URLSearchParams();
            Object.entries(fields).forEach(([key, value]) => {
                if (value.trim()) query.set(key, key === 'from' || key === 'to' ? dateInputToISO(value) : value.trim());
            });
            onApply(query.toString());
        }}>
            <div className="page-toolbar !items-end">
                <div><label htmlFor={id + '-action'} className="field-label text-caption">操作类型</label>
                    <Select id={id + '-action'} aria-label="操作类型" className="w-[var(--filter-select-width)]" value={fields.action} onValueChange={(action) => setFields({ ...fields, action })}
                        options={[{ value: '', label: '全部类型', icon: IconStack2 }, ...actionOptions]} />
                </div>
                <div><label className="field-label text-caption" htmlFor={id + '-from'}>开始（{CONSOLE_TIME_ZONE_LABEL}）</label>
                    <DateTimePicker id={id + '-from'} label="开始时间" value={fields.from} onChange={from => setFields({ ...fields, from })} className="w-[var(--filter-datetime-width)]" />
                </div>
                <div><label className="field-label text-caption" htmlFor={id + '-to'}>结束（不含，{CONSOLE_TIME_ZONE_LABEL}）</label>
                    <DateTimePicker id={id + '-to'} label="结束时间（不含）" value={fields.to} onChange={to => setFields({ ...fields, to })} className="w-[var(--filter-datetime-width)]"
                        invalid={dateError} describedBy={dateError ? id + '-error' : undefined} />
                </div>
                <CollapsibleTrigger asChild><Button type="button" variant="subtle">
                    <IconChevronRight aria-hidden="true" className="disclosure-icon icon-small" />
                    更多筛选{extraCount ? `（${extraCount}）` : ''}
                </Button></CollapsibleTrigger>
                <Button type="submit" disabled={loading || !pending} variant={pending ? 'default' : 'secondary'}>筛选</Button>
                <Button type="button" variant="subtle" disabled={!Object.values(fields).some(Boolean) && !initialQuery && !actorQuery && !targetQuery} onClick={clear}>清除</Button>
                {onRefresh && <IconButton label="刷新" variant="subtle" disabled={loading} aria-busy={loading} onClick={onRefresh}><IconRefresh aria-hidden="true" /></IconButton>}
            </div>
            {dateError && <p id={id + '-error'} role="alert" className="mb-3 text-caption text-destructive">结束时间须晚于开始时间</p>}
            <CollapsibleContent>
                <div className="mb-3 grid gap-4 rounded-lg bg-muted/30 p-3 sm:grid-cols-2">
                    <UserPicker label="搜索操作人" idPrefix="audit-actor" inputRef={actorInput} value={actor} query={actorQuery}
                        validationMessage={validated && actorQuery.trim() ? '请从搜索结果选择操作人，或清除搜索后按 ID 查询' : undefined}
                        onQueryChange={setActorQuery} onChange={(user) => { setActor(user); setFields((previous) => ({ ...previous, actorId: user?.id ?? '' })); }} />
                    <UserPicker label="搜索对象" idPrefix="audit-target" inputRef={targetInput} value={target} query={targetQuery}
                        validationMessage={validated && targetQuery.trim() ? '请从搜索结果选择对象，或清除搜索后按 ID 查询' : undefined}
                        onQueryChange={setTargetQuery} onChange={(user) => { setTarget(user); setFields((previous) => ({ ...previous, resourceId: user?.id ?? '' })); }} />
                    <Disclosure className="sm:col-span-2" title="按 ID 精确查询" open={exact} onOpenChange={setExact}>
                        <p className="muted-text mt-2 text-caption">搜索覆盖当前有效账号；历史账号或无法搜索的人员可按 ID 查询。</p>
                        <div className="mt-3 grid gap-3 sm:grid-cols-2">
                            <label className="text-ui">操作人 ID
                                <Input className="mt-1.5" value={fields.actorId} placeholder="用户 UUID" onChange={(event) => {
                                    setActor(undefined); setActorQuery(''); setFields({ ...fields, actorId: event.target.value });
                                }} />
                            </label>
                            <label className="text-ui">对象 ID
                                <Input className="mt-1.5" value={fields.resourceId} placeholder="成员 UUID" onChange={(event) => {
                                    setTarget(undefined); setTargetQuery(''); setFields({ ...fields, resourceId: event.target.value });
                                }} />
                            </label>
                        </div>
                    </Disclosure>
                </div>
            </CollapsibleContent>
        </form>
        </Collapsible>
    );
}

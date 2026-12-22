import { DocumentTypeIcon } from './DocumentTypeIcon';
import { ContextResourceChip } from './ContextResourceChip';
import { ExecutionResourceLoading } from './ExecutionResourceLoading';
import { useEffect, useRef, useState, type MutableRefObject } from 'react';
import { Button } from '@gate/gate-ui';
import { Dialog, InlineLoading, PopupMenu } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconRefresh } from '@/ui/icons';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { request } from '@/utils/request';
import { FileText } from 'lucide-react';
import { get } from './api';
import { TaskMaterialPicker, type TaskMaterial } from './TaskMaterialPicker';
import { RequestIcon } from './ExecutionTools';

export type HubItem = { id: string; name: string; displayName?: string; description?: string; inlineOffset?: number };
export type RequestContextChoice = { excludedWorkflowAgentIDs?: string[]; excludedWorkflowSkillIDs?: string[]; configuredResources?: { agent?: HubItem; agentIDs?: string[]; directSkillIDs?: string[]; skills: HubItem[] }; permissionMode?: import('./Permissions').PermissionMode; agent?: HubItem & { skills?: HubItem[] }; skills: HubItem[]; materials?: TaskMaterial[] };
export const selectionPayload = (choice: RequestContextChoice) => ({ ...(choice.excludedWorkflowAgentIDs?.length ? { excluded_workflow_agent_ids: choice.excludedWorkflowAgentIDs } : {}), ...(choice.excludedWorkflowSkillIDs?.length ? { excluded_workflow_skill_ids: choice.excludedWorkflowSkillIDs } : {}), ...(choice.skills.some((item) => Number.isInteger(item.inlineOffset) && item.inlineOffset! >= 0) ? { skill_mentions: choice.skills.filter((item) => Number.isInteger(item.inlineOffset) && item.inlineOffset! >= 0).map((item) => ({ skill_id: item.id, offset: item.inlineOffset! })) } : {}), ...(choice.permissionMode ? { permission_mode: choice.permissionMode } : {}), ...(choice.materials?.length ? { material_ids: choice.materials.map((item) => item.id) } : {}), ...(choice.agent ? { agent_id: choice.agent.id } : {}), ...(choice.skills.length ? { skill_ids: choice.skills.map((item) => item.id) } : {}) });
const selectedSkills = (choice: RequestContextChoice) => [...new Map([...choice.skills, ...(choice.agent?.skills ?? []), ...(choice.configuredResources?.skills ?? [])].map((item) => [item.id, item])).values()];
const limitMessage = '手动选择与 Agent 关联的 Skills 去重后最多 8 个，请调整选择或 Agent 配置';

export type ContextShortcut = { key: string; kind: 'skill' | 'agent'; query: string; onDone: (skill?: HubItem) => void; onClose: () => void };
export function RequestContextPicker({ value, disabled, onChange, workItemID, workflowStepID, shortcut, keyboard }: { workflowStepID?: string; shortcut?: ContextShortcut; keyboard?: MutableRefObject<((event: KeyboardEvent) => boolean) | undefined>; provider?: string; workItemID?: string; value: RequestContextChoice; disabled: boolean; onChange: (value: RequestContextChoice) => void }) {
    const [materialItems, setMaterialItems] = useState<TaskMaterial[]>([]);
    const [materialsLoading, setMaterialsLoading] = useState(false);
    const [materialsError, setMaterialsError] = useState('');
    const [menu, setMenu] = useState(false);
    const [materialsOpen, setMaterialsOpen] = useState(false);
    const [dialogKind, setKind] = useState<'skill' | 'agent'>();
    const kind = shortcut?.kind ?? dialogKind;
    const [active, setActive] = useState(0);
    const latestShortcut = useRef(shortcut); latestShortcut.current = shortcut;
    const [items, setItems] = useState<HubItem[]>([]);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [search, setSearch] = useState('');
    const [retry, setRetry] = useState(0);
    const [checking, setChecking] = useState<string>();
    const [unavailable, setUnavailable] = useState<Record<string, string>>({});
    const [selectionError, setSelectionError] = useState('');
    const generation = useRef(0);
    const pending = useRef(false);
    const latest = useRef({ value, disabled, onChange });
    latest.current = { value, disabled, onChange };
    useEffect(() => {
        if (disabled) { generation.current += 1; pending.current = false; setChecking(undefined); }
    }, [disabled]);
    useEffect(() => {
        generation.current += 1;
        pending.current = false;
        setChecking(undefined); setUnavailable({}); setSelectionError('');
        if (!kind) return;
        let disposed = false;
        setLoading(true); setError(''); setItems([]); setSearch('');
        const urls = [kind === 'skill' ? '/api/execution/skills' : '/api/execution/agents'];
        void Promise.all(urls.map(async (url) => (await request.get<{ list: HubItem[] }>(url, { skipErrorToast: true })).data.list)).then((lists) => {
            if (!disposed) setItems([...new Map(lists.flat().map((item) => [item.id, item])).values()]);
        }).catch(() => { if (!disposed) setError('读取可用资源失败，请重试'); }).finally(() => { if (!disposed) setLoading(false); });
        return () => { disposed = true; generation.current += 1; };
    }, [kind, retry]);
    const includeMaterials = shortcut?.kind === 'skill' && !!workItemID;
    useEffect(() => {
        setMaterialItems([]); setMaterialsError(''); setMaterialsLoading(false);
        if (!includeMaterials || !workItemID) return;
        let disposed = false;
        setMaterialsLoading(true);
        void get<{ items: TaskMaterial[] }>(`/work-items/${encodeURIComponent(workItemID)}/materials${workflowStepID ? `?workflow_step_id=${encodeURIComponent(workflowStepID)}` : ''}`)
            .then((data) => { if (!disposed) setMaterialItems(data.items); })
            .catch(() => { if (!disposed) setMaterialsError('任务资料读取失败或无权访问，请重试'); })
            .finally(() => { if (!disposed) setMaterialsLoading(false); });
        return () => { disposed = true; };
    }, [includeMaterials, workItemID, workflowStepID, retry]);
    function chooseMaterial(item: TaskMaterial) {
        if (disabled || item.unavailable) return;
        const materials = value.materials ?? [];
        if (materials.some((row) => row.id === item.id)) { shortcut?.onDone(); return; }
        if (materials.filter(item => !item.workflowInherited).length >= 8) { setSelectionError('任务资料最多选择 8 份，请先移除部分已选资料'); return; }
        onChange({ ...value, materials: [...materials, item] });
        shortcut?.onDone();
    }
    async function choose(item: HubItem) {
        if (disabled || pending.current) return;
        setSelectionError('');
        if (shortcut && (kind === 'agent' ? value.agent?.id === item.id : selectedSkills(value).some((skill) => skill.id === item.id))) { shortcut.onDone(kind === 'skill' ? item : undefined); return; }
        if (kind === 'agent' && value.agent?.id === item.id) {
            onChange({ ...value, agent: undefined });
            return;
        }
        if (kind === 'skill' && value.skills.some((skill) => skill.id === item.id)) {
            onChange({ ...value, skills: value.skills.filter((skill) => skill.id !== item.id) });
            return;
        }
        const current = generation.current;
        const requestedShortcut = shortcut;
        pending.current = true; setChecking(item.id);
        try {
            let dependencies: HubItem[] = [];
            if (kind === 'agent') {
                const { data } = await request.get<{ skills: HubItem[] }>(`/api/execution/agents/${encodeURIComponent(item.id)}/context`, { skipErrorToast: true });
                if (!Array.isArray(data.skills)) throw new Error('读取 Agent 关联 Skills 失败');
                dependencies = data.skills;
            } else {
                const { data } = await request.get<{ available: boolean }>(`/api/execution/skills/${encodeURIComponent(item.id)}/package`, { skipErrorToast: true });
                if (!data.available) throw new Error('该 Skill 暂无可下载的完整包，请先在 Skill Hub 上传 ZIP 包');
            }
            if (current !== generation.current || latest.current.disabled || requestedShortcut?.key !== latestShortcut.current?.key) return;
            const selected = latest.current.value;
            const next = kind === 'agent' ? { ...selected, agent: { ...item, skills: dependencies } } : { ...selected, skills: [...selected.skills.filter((skill) => skill.id !== item.id), item] };
            if (selectedSkills(next).length > 8) { setSelectionError(limitMessage); return; }
            latest.current.onChange(next);
            latestShortcut.current?.onDone(kind === 'skill' ? item : undefined);
        } catch (cause) {
            if (current !== generation.current) return;
            const message = cause instanceof Error ? cause.message : '';
            const reason = `${kind === 'agent' ? 'Agent 及关联 Skills 校验失败' : '完整包校验失败'}：${message || '读取失败，请稍后重试'}`;
            setUnavailable((previous) => ({ ...previous, [item.id]: reason }));
        } finally {
            if (current === generation.current) { pending.current = false; setChecking(undefined); }
        }
    }
    const filtered = items.filter((item) => `${item.displayName || item.name} ${item.description || ''}`.toLowerCase().includes((shortcut?.query ?? search).toLowerCase()));
    const filteredMaterials = materialItems.filter((item) => `${item.name} ${item.source ?? ''}`.toLowerCase().includes((shortcut?.query ?? '').toLowerCase()));
    const options = [
        ...(includeMaterials ? filteredMaterials.map((item) => ({ key: `material:${item.id}`, group: '任务资料', name: item.name, description: item.unavailable || item.source || (item.version ? `版本 ${item.version}` : ''), disabled: disabled || !!checking || !!item.unavailable || ((value.materials?.filter(item => !item.workflowInherited).length ?? 0) >= 8 && !value.materials?.some((row) => row.id === item.id)), checking: false, material: item, choose: () => chooseMaterial(item) })) : []),
        ...filtered.map((item) => ({ key: `${kind}:${item.id}`, group: kind === 'agent' ? 'Agents' : 'Skills', name: item.displayName || item.name, description: unavailable[item.id] || item.description || '', disabled: disabled || !!checking || !!unavailable[item.id], checking: checking === item.id, material: undefined, choose: () => void choose(item) })),
    ];
    useEffect(() => { generation.current += 1; pending.current = false; setChecking(undefined); }, [shortcut?.key]);
    useEffect(() => { setActive(0); }, [shortcut?.query, kind, items, materialItems]);
    useEffect(() => {
        if (!keyboard) return;
        keyboard.current = (event) => {
            if (!shortcut || event.isComposing || event.keyCode === 229) return false;
            if (event.key === 'Escape') { event.preventDefault(); shortcut.onClose(); return true; }
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                setActive((index) => options.length ? (index + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length : 0);
                return true;
            }
            if (event.key === 'Enter') {
                event.preventDefault();
                if (!event.repeat && options[active] && !options[active].disabled) options[active].choose();
                return true;
            }
            return false;
        };
        return () => { keyboard.current = undefined; };
    });
    useEffect(() => { if (shortcut) document.getElementById('cli-shortcut-option-' + active)?.scrollIntoView?.({ block: 'nearest' }); }, [active, shortcut?.kind, shortcut?.query]);
    if (shortcut) return <div className="cli-context-suggestions" onMouseDown={(event) => event.preventDefault()}>
        <div role="listbox" id="cli-context-suggestions" aria-label={kind === 'agent' ? 'Agents 列表' : 'Skills 和任务资料列表'}>
            {options.map((item, index) => <div key={item.key}>
                {(index === 0 || options[index - 1].group !== item.group) && <div className="cli-request-hint">{item.group}</div>}
                <button type="button" role="option" id={'cli-shortcut-option-' + index} aria-selected={index === active} disabled={item.disabled} className="cli-request-option" title={[item.name, item.description].filter(Boolean).join(' · ')} onMouseEnter={() => setActive(index)} onClick={item.choose}>
                    {item.material ? <DocumentTypeIcon {...item.material} /> : <RequestIcon name={kind!} />}<span><strong>{item.name}</strong>{item.material?.kind === 'LINK' && <small>{item.material.linkLabel || 'Lark 链接'}</small>}{item.description && <small>{item.description}</small>}</span>{item.checking && <InlineLoading />}
                </button>
            </div>)}
            {!options.length && !loading && !materialsLoading && !error && !materialsError && <EmptyState variant="compact" label="暂无可用资源" />}
        </div>
        {(loading || materialsLoading) && <div className="cli-request-hint"><InlineLoading />{loading ? '正在加载可用资源' : '正在加载任务资料'}</div>}
        {[error, materialsError].filter(Boolean).map((message) => <p role="alert" key={message}>{message}<button type="button" onClick={() => setRetry((n) => n + 1)}>重试</button></p>)}
        {selectionError && <p role="alert">{selectionError}</p>}
        {!!Object.keys(unavailable).length && <button type="button" disabled={!!checking} onClick={() => setRetry((n) => n + 1)}>重新检查可用资源</button>}
    </div>;
    if (workflowStepID && workItemID) return <>
        <button type="button" disabled={disabled} className="cli-tool-trigger cli-context-trigger" aria-label="添加到本次请求" aria-expanded={materialsOpen && !disabled} onClick={() => setMaterialsOpen(!materialsOpen)}><RequestIcon name="plus" /></button>
        <TaskMaterialPicker inline workflowStepID={workflowStepID} workItemID={workItemID} open={materialsOpen && !disabled} onClose={() => setMaterialsOpen(false)} value={value.materials ?? []} disabled={disabled} onChange={(materials) => onChange({ ...value, materials })} />
    </>;
    return <>
        <PopupMenu open={menu && !disabled} onOpenChange={setMenu} disabled={disabled}>
            <PopupMenu.Trigger><button type="button" disabled={disabled} className="cli-tool-trigger cli-context-trigger" aria-label="添加到本次请求"><RequestIcon name="plus" /></button></PopupMenu.Trigger>
            <PopupMenu.Content side="top" align="start" classNames={{ content: 'cli-request-popup' }} styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal } }} popupRender={() => <>
                <div className="cli-request-hint">添加到本次请求</div>
                {workItemID && <button type="button" className="cli-request-option" onClick={() => { setMenu(false); setMaterialsOpen(true); }}><FileText size={18} aria-hidden /><span><strong>任务资料</strong><small>任务说明、关联文档与可读取附件</small></span></button>}
                {!workflowStepID && (['skill', 'agent'] as const).map((item) => <button type="button" className="cli-request-option" key={item} onClick={() => { setMenu(false); setKind(item); }}><RequestIcon name={item} /><span><strong>{item === 'skill' ? 'Skills' : '@ Agent'}</strong><small>{item === 'skill' ? '从 Skills Hub 选择' : '从 Agent Hub 选择执行角色'}</small></span></button>)}
            </>} />
        </PopupMenu>
        {workItemID && <TaskMaterialPicker workflowStepID={workflowStepID} workItemID={workItemID} open={materialsOpen} onClose={() => setMaterialsOpen(false)} value={value.materials ?? []} disabled={disabled} onChange={(materials) => onChange({ ...value, materials })} />}
        <Dialog open={!!kind} onOpenChange={(open) => { if (!open) setKind(undefined); }}><Dialog.Content title={kind === 'skill' ? '选择 Skills' : '选择 Agent'} type="md" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
            <input className="cli-path-input" aria-label="搜索可用资源" placeholder="搜索名称或描述" value={search} onChange={(e) => setSearch(e.target.value)} />
            {kind === 'agent' && <p className="cli-request-hint">选择后将使用该 Agent 的指令及关联 Skills</p>}
            <div className="cli-hub-options">{loading ? <ExecutionResourceLoading kind="hub" label={kind === 'skill' ? '正在加载 Skills' : '正在加载 Agent'} /> : error ? <p role="alert">{error}<button type="button" onClick={() => setRetry((n) => n + 1)}>重试</button></p> : !filtered.length ? <EmptyState label="暂无可用资源" /> : filtered.map((item) => {
                const chosen = kind === 'agent' ? value.agent?.id === item.id : value.skills.some((skill) => skill.id === item.id);
                const inherited = kind === 'skill' && !!value.agent?.skills?.some((skill) => skill.id === item.id);
                return <button type="button" key={item.id} className={`cli-request-option${unavailable[item.id] ? ' cli-request-option-unavailable' : ''}`} aria-pressed={chosen || inherited} disabled={disabled || !!checking || (!chosen && !!unavailable[item.id])} onClick={() => { void choose(item); }}><RequestIcon name={kind!} /><span><strong>{item.displayName || item.name}{unavailable[item.id] && <span className="cli-resource-unavailable">不可用</span>}</strong><small>{unavailable[item.id] || (inherited ? `来自 Agent · ${value.agent?.name}${chosen ? ' · 同时手动选择' : ''}` : item.description)}</small></span>{checking === item.id ? <InlineLoading /> : <span aria-hidden>{chosen || inherited ? '✓' : ''}</span>}</button>;
            })}</div>
            {selectionError && <p role="alert">{selectionError}</p>}
            <Dialog.Footer><div className="cli-resource-footer">
                <span className="cli-resource-count" aria-live="polite">{kind === 'skill' ? <>已选 {selectedSkills(value).length}/8{value.agent?.skills?.length ? <> · 含 Agent 关联 {new Set(value.agent.skills.map((item) => item.id)).size} 个</> : null}</> : value.agent ? <>关联 Skills {new Set((value.agent.skills ?? []).map((item) => item.id)).size} 个</> : null}</span>
                <div className="cli-resource-actions">
                    {!!Object.keys(unavailable).length && <button type="button" className="cli-resource-recheck" aria-label="重新检查可用资源" title="重新检查可用资源" disabled={!!checking} onClick={() => setRetry((n) => n + 1)}><IconRefresh size={18} stroke={1.5} aria-hidden="true" /></button>}
                    <Button type="primary" onClick={() => setKind(undefined)}>完成</Button>
                </div>
            </div></Dialog.Footer>
        </Dialog.Content></Dialog>
    </>;
}

export function RequestContextChips({ value, disabled, onChange, workItemID, workflowStepID, inlineSkills = false }: { workflowStepID?: string; inlineSkills?: boolean; workItemID?: string; value: RequestContextChoice; disabled: boolean; onChange: (value: RequestContextChoice) => void }) {
    const [expanded, setExpanded] = useState(false);
    const [detail, setDetail] = useState<{ id: string; name: string; description: string }>();
    const [preview, setPreview] = useState<{ content?: string; unavailable?: string }>();
    const materialDetail = detail && value.materials?.some((item) => item.id === detail.id);
    useEffect(() => {
        setPreview(undefined);
        if (!detail || !materialDetail || !workItemID) return;
        let disposed = false;
        void get<{ content?: string; unavailable?: string }>(`/work-items/${encodeURIComponent(workItemID)}/materials?id=${encodeURIComponent(detail.id)}${workflowStepID ? `&workflow_step_id=${encodeURIComponent(workflowStepID)}` : ''}`).then((data) => { if (!disposed) setPreview(data); }).catch(() => { if (!disposed) setPreview({ unavailable: '资料已失效或暂时无法读取，请重新选择' }); });
        return () => { disposed = true; };
    }, [detail, materialDetail, workItemID, workflowStepID]);
    const rows = [
        ...(value.configuredResources?.agent ? [{ kind: 'agent' as const, id: `configured:${value.configuredResources.agent.id}`, name: value.configuredResources.agent.name, description: '来自 Workflow 节点配置', removeLabel: `移除 Agent ${value.configuredResources.agent.name}`, remove: () => onChange({ ...value, excludedWorkflowAgentIDs: [...new Set([...(value.excludedWorkflowAgentIDs || []), ...(value.configuredResources!.agentIDs || [value.configuredResources!.agent!.id])])], configuredResources: { ...value.configuredResources!, agent: undefined, skills: value.configuredResources!.skills.filter(skill => value.configuredResources!.directSkillIDs?.includes(skill.id)) } }) }] : []),
        ...(value.agent ? [{ kind: 'agent' as const, id: `agent:${value.agent.id}`, name: value.agent.name, removeLabel: `移除 Agent ${value.agent.name}`, description: value.agent.description || '本次请求的执行角色', remove: () => onChange({ ...value, agent: undefined }) }] : []),
        ...selectedSkills(value).filter((item) => !inlineSkills || !value.skills.some((skill) => skill.id === item.id)).map((item) => {
            const inherited = value.agent?.skills?.some((skill) => skill.id === item.id);
            return { kind: 'skill' as const, id: `skill:${item.id}`, name: item.displayName || item.name, removeLabel: `移除 Skill ${item.displayName || item.name}`, description: inherited ? `来自 Agent · ${value.agent?.name}${value.skills.some((skill) => skill.id === item.id) ? ' · 同时手动选择' : ''}` : item.description || '本次请求的 Skill', remove: inherited ? undefined : () => onChange({ ...value, skills: value.skills.filter((skill) => skill.id !== item.id), ...(value.configuredResources?.skills.some(skill => skill.id === item.id) ? { excludedWorkflowSkillIDs: [...new Set([...(value.excludedWorkflowSkillIDs || []), item.id])], configuredResources: { ...value.configuredResources, skills: value.configuredResources.skills.filter(skill => skill.id !== item.id) } } : {}) }) };
        }),
        ...(value.materials ?? []).map((item) => ({ kind: 'document' as const, id: item.id, name: item.name, removeLabel: `移除资料 ${item.name}`, description: item.workflowInherited ? '前序节点生成的产物，自动引用且不可取消' : `任务资料 · 发送时重新校验权限并保存正文快照${item.version ? ` · 版本 ${item.version}` : ''}`, remove: item.workflowInherited ? undefined : () => onChange({ ...value, materials: value.materials?.filter((row) => row.id !== item.id) }) })),
    ];
    if (!rows.length) return null;
    return <><div className="cli-context-chips">{(expanded ? rows : rows.slice(0, 3)).map((item) => <ContextResourceChip key={item.id} kind={item.kind} document={item.kind === 'document' ? value.materials?.find(material => material.id === item.id) : undefined} name={item.name} description={item.description} label={`查看已选资源 ${item.kind === 'agent' ? '@ ' : ''}${item.name}`} onPreview={() => setDetail(item)} onRemove={item.remove} removeLabel={item.removeLabel} disabled={disabled} />)}{rows.length > 3 && <button type="button" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>{expanded ? '收起' : `+${rows.length - 3}`}</button>}</div>
        <Dialog open={!!detail} onOpenChange={(open) => { if (!open) setDetail(undefined); }}><Dialog.Content title={detail?.name || '已选资料'} type="sm" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><p>{detail?.description}</p>{materialDetail && workItemID && <div className="cli-material-preview">{!preview ? <InlineLoading /> : preview.unavailable ? <p role="alert">{preview.unavailable}</p> : <pre>{preview.content}</pre>}</div>}</Dialog.Content></Dialog>
    </>;
}

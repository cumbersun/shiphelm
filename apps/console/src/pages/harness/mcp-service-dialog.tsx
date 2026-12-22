import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Select } from '@/components/ui/select';

export interface McpConfiguration {
    key: string; display_name: string; endpoint: string; transport: 'streamable-http';
    status: 'active' | 'inactive'; auth_mode: 'none' | 'header_inject';
    headers_template: Record<string, string>; catalog_headers_template: Record<string, string>;
    call_context: {mode: 'http-header' | '_meta'; template: Record<string, string>};
}
export interface McpEditing {revision: string; configuration: McpConfiguration; headers: string; catalogHeaders: string; context: string}
export function mcpEditor(configuration?: McpConfiguration, revision = '0'): McpEditing {
    const value = configuration ?? {key: '', display_name: '', endpoint: '', transport: 'streamable-http', status: 'active', auth_mode: 'none', headers_template: {}, catalog_headers_template: {}, call_context: {mode: '_meta', template: {}}};
    return {revision, configuration: value, headers: JSON.stringify(value.headers_template, null, 2), catalogHeaders: JSON.stringify(value.catalog_headers_template, null, 2), context: JSON.stringify(value.call_context.template, null, 2)};
}
function object(text: string, label: string): Record<string, string> {
    let value: unknown;
    try {value = JSON.parse(text);} catch {throw new Error(`${label}不是合法的 JSON 对象。`);}
    if (!value || typeof value !== 'object' || Array.isArray(value) || Object.values(value).some(item => typeof item !== 'string')) throw new Error(`${label}必须是键和值均为文本的 JSON 对象。`);
    return value as Record<string, string>;
}
export function mcpEditorConfiguration(editing: McpEditing): McpConfiguration {
    return {...editing.configuration,
        headers_template: editing.configuration.auth_mode === 'none' ? {} : object(editing.headers, '用户调用认证头'),
        catalog_headers_template: editing.configuration.auth_mode === 'none' ? {} : object(editing.catalogHeaders, '目录同步认证头'),
        call_context: {...editing.configuration.call_context, template: object(editing.context, '调用上下文')},
    };
}

/** Console owns all controls/themes; closing preserves state until Radix finishes restoring focus. */
export function McpServiceDialog({value, onChange, open, onOpenChange, onAfterClose, busy, error, onSubmit}: {
    value: McpEditing | undefined; onChange: (value: McpEditing) => void; open: boolean;
    onOpenChange: (open: boolean) => void; onAfterClose: () => void; busy: boolean; error: string; onSubmit: () => void;
}) {
    function field<K extends keyof McpConfiguration>(key: K, next: McpConfiguration[K]) {if(value) onChange({...value, configuration: {...value.configuration, [key]: next}});}
    return <Dialog open={open} onOpenChange={onOpenChange} title={value?.revision === '0' ? '新增 MCP 服务' : '编辑 MCP 服务'} busy={busy} onAfterClose={onAfterClose}>
        {value && <form className="space-y-4" onSubmit={event => {event.preventDefault(); onSubmit();}}>
            <label className="grid gap-1 text-ui">服务标识<input className="field" value={value.configuration.key} disabled={busy || value.revision !== '0'} onChange={event => field('key',event.target.value)} required pattern="[a-z][a-z0-9_-]{0,31}" placeholder="如 internal_search"/></label>
            <label className="grid gap-1 text-ui">服务名称<input className="field" value={value.configuration.display_name} disabled={busy} onChange={event => field('display_name',event.target.value)} required maxLength={128}/></label>
            <label className="grid gap-1 text-ui">MCP 地址<input className="field" value={value.configuration.endpoint} disabled={busy} onChange={event => field('endpoint',event.target.value)} required type="url" placeholder="https://example.com/mcp"/></label>
            <p className="muted-text text-caption">Streamable HTTP。认证信息不放入地址；环境中的 HTTP 例外由 Nacos 配置。</p>
            <label className="grid gap-1 text-ui">状态<Select value={value.configuration.status} disabled={busy} onValueChange={next => field('status',next as McpConfiguration['status'])} options={[{value:'active',label:'启用'},{value:'inactive',label:'停用'}]}/></label>
            <label className="grid gap-1 text-ui">认证方式<Select value={value.configuration.auth_mode} disabled={busy} onValueChange={next => field('auth_mode',next as McpConfiguration['auth_mode'])} options={[{value:'none',label:'无需认证'},{value:'header_inject',label:'请求头认证'}]}/></label>
            {value.configuration.auth_mode === 'header_inject' && <>
                <label className="grid gap-1 text-ui">目录同步认证头<textarea className="field min-h-24 font-mono" value={value.catalogHeaders} disabled={busy} onChange={event => onChange({...value,catalogHeaders:event.target.value})} spellCheck={false}/></label>
                <p className="muted-text text-caption">目录凭据只用于同步工具。保留「[已配置，保持不变]」会沿用已保存的值；更新凭据时替换该值，填写 {'{}'} 会清空这组请求头。</p>
                <label className="grid gap-1 text-ui">用户调用认证头<textarea className="field min-h-24 font-mono" value={value.headers} disabled={busy} onChange={event => onChange({...value,headers:event.target.value})} spellCheck={false}/></label>
                <p className="muted-text text-caption">工具调用可使用当前用户的上下文变量。</p>
            </>}
            <label className="grid gap-1 text-ui">调用上下文传递方式<Select value={value.configuration.call_context.mode} disabled={busy} onValueChange={next => field('call_context',{...value.configuration.call_context,mode:next as McpConfiguration['call_context']['mode']})} options={[{value:'_meta',label:'MCP _meta'},{value:'http-header',label:'HTTP 请求头'}]}/></label>
            <label className="grid gap-1 text-ui">调用上下文模板<textarea className="field min-h-24 font-mono" value={value.context} disabled={busy} onChange={event => onChange({...value,context:event.target.value})} spellCheck={false}/></label>
            <p className="muted-text text-caption">停用服务后，绑定它的专家不能继续调用；原专家和工具 Schema 不会自动修改。</p>
            {error && <p role="alert" className="text-body text-destructive">{error}</p>}
            <div className="flex justify-end gap-2"><Button variant="secondary" type="button" disabled={busy} onClick={() => onOpenChange(false)}>取消</Button><Button type="submit" disabled={busy} aria-busy={busy}>{busy ? '保存中…' : '保存服务'}</Button></div>
        </form>}
    </Dialog>;
}

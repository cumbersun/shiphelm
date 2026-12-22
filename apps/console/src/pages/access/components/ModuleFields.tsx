import { Disclosure } from '@/components/ui/disclosure';
import { Checkbox } from '@/components/ui/checkbox';
import { businessModules } from '@/modules/registry';
import type { Role } from '@/lib/types';
export function ModuleFields({ role, value, onChange }: { role: Role; value: string[]; onChange: (value: string[]) => void }) {
    const choices = <div className="grid gap-1 sm:grid-cols-2">
        {businessModules.map((module) => <label key={module.key} className="flex min-h-[var(--menu-row)] cursor-pointer items-center gap-3 rounded-md px-2 py-2 text-body hover:bg-muted">
            <Checkbox checked={value.includes(module.key)} onChange={(event) => onChange(event.target.checked ? [...value, module.key] : value.filter((key) => key !== module.key))} />
            <span className="option-label"><module.icon aria-hidden="true" />{module.title}</span>
        </label>)}
    </div>;
    return <fieldset>
        <legend className="field-label">业务模块</legend>
        {role === 'admin' ? <>
            <p className="text-body">管理员拥有全部模块权限。</p>
            <Disclosure className="mt-3" title={<>降为普通成员后的模块（{value.length}）</>}>
                <p className="muted-text my-2 text-caption">当前保留这些授权，降级前请核对；不影响管理员当前权限。</p>
                {choices}
            </Disclosure>
        </> : choices}
        {role === 'member' && !value.length && <p className="muted-text mt-2 text-caption">未选择模块时，该成员进入后台后将看到未分配模块提示。</p>}
        <Disclosure className="mt-3" title="模块用途">
            <dl className="mt-2 space-y-2 text-caption">
                {businessModules.map((module) => <div key={module.key}><dt className="font-medium option-label"><module.icon aria-hidden="true" />{module.title}</dt><dd className="muted-text mt-1">{module.description}</dd></div>)}
            </dl>
        </Disclosure>
    </fieldset>;
}

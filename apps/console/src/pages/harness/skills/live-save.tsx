import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';

// Preserve Limen's cancel/discard/save decision and await the actual version commit.
type Decision = 'cancel' | 'discard' | 'save';
type Confirm = () => Promise<Decision>;
const Context = createContext<Confirm | null>(null);
export function SkillLiveSaveProvider({children}: {children: ReactNode}) {
    const [open,setOpen] = useState(false), resolver = useRef<(value: Decision) => void>();
    useEffect(() => () => {resolver.current?.('cancel'); resolver.current = undefined;}, []);
    const confirm = useCallback(() => new Promise<Decision>(resolve => {resolver.current?.('cancel'); resolver.current = resolve; setOpen(true);}), []);
    function settle(value: Decision) {const resolve = resolver.current; resolver.current = undefined; setOpen(false); resolve?.(value);}
    return <Context.Provider value={confirm}>{children}<Dialog open={open} nested title="未保存的更改" description="当前文件尚未保存。保存库内新版本不会修改已发布专家。" dismissOnOutside={false} onOpenChange={next => {if (!next) settle('cancel');}}>
        <div className="flex justify-end gap-2"><Button variant="secondary" onClick={() => settle('cancel')}>取消</Button><Button variant="subtle" onClick={() => settle('discard')}>不保存</Button><Button onClick={() => settle('save')}>保存</Button></div>
    </Dialog></Context.Provider>;
}
export async function resolveSkillLiveSave(dirty: boolean, confirm: Confirm, persist: () => Promise<boolean>) {
    if (!dirty) return true;
    const choice = await confirm();
    return choice === 'cancel' ? false : choice === 'save' ? persist() : true;
}
export function useSkillLiveSave() {const value = useContext(Context); if (!value) throw new Error('Missing SkillLiveSaveProvider'); return value;}

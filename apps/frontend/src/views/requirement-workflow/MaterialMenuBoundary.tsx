import { createContext, useCallback, useContext, useState, type ReactNode } from 'react';

const Context = createContext({ open: false, setOpen: (_id: string, _open: boolean) => {} });
export const useMaterialMenu = () => useContext(Context);

// Gate dialogs and the Radix document menu listen for Escape independently.
// Keep the enclosing dialog open while its document menu handles the key.
export function MaterialMenuBoundary({ children }: { children: ReactNode }) {
    const [menus, setMenus] = useState<Set<string>>(() => new Set());
    const setOpen = useCallback((id: string, open: boolean) => {
        setMenus((previous) => {
            if (previous.has(id) === open) return previous;
            const next = new Set(previous);
            if (open) next.add(id); else next.delete(id);
            return next;
        });
    }, []);
    return <Context.Provider value={{ open: menus.size > 0, setOpen }}>{children}</Context.Provider>;
}

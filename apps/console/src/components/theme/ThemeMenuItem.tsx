import { useEffect, useState } from 'react';
import { IconMoon, IconSun } from '@/components/ui/icons';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { applyTheme, currentTheme, storedTheme, THEME_STORAGE_KEY, THEME_CHANGE_EVENT } from './theme';
import type { Theme } from './theme';
// Subscribe at the account trigger level so closed menus still track other tabs.
export function useConsoleTheme() {
    const [theme, setTheme] = useState(currentTheme);
    useEffect(() => {
        const sync = (event: StorageEvent) => {
            if (event.key !== THEME_STORAGE_KEY && event.key !== null) return;
            const next = event.newValue === 'dark' ? 'dark' : 'light';
            applyTheme(next, false);
            setTheme(next);
        };
        const syncLocal = () => setTheme(currentTheme());
        const syncStored = () => { const next = storedTheme(); applyTheme(next, false); setTheme(next); };
        syncStored();
        window.addEventListener('focus', syncStored);
        window.addEventListener('storage', sync);
        window.addEventListener(THEME_CHANGE_EVENT, syncLocal);
        return () => {
            window.removeEventListener('storage', sync);
            window.removeEventListener('focus', syncStored);
            window.removeEventListener(THEME_CHANGE_EVENT, syncLocal);
        };
    }, []);
    return { theme, toggle: () => applyTheme(currentTheme() === 'light' ? 'dark' : 'light') };
}
export function ThemeMenuItem({ theme, onToggle }: { theme: Theme; onToggle: () => void }) {
    const label = theme === 'light' ? '切换到深色模式' : '切换到浅色模式';
    return (
        <DropdownMenuItem
            onSelect={onToggle}
        >
            {theme === 'light' ? <IconMoon aria-hidden="true" /> : <IconSun aria-hidden="true" />}
            {label}
        </DropdownMenuItem>
    );
}

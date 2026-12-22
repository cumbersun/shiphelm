import { useId, type ReactNode } from 'react';
import { Button } from './button';
import { ScrollArea } from './scroll-area';

/** Console-owned tabs: one tab stop, arrow/Home/End navigation, labelled panel. */
export function ConfigurationTabs({value, onValueChange, items, children}: {
    value: string; onValueChange: (value: string) => void;
    items: {value: string; label: string}[]; children: ReactNode;
}) {
    const id = useId();
    return <>
        <ScrollArea label="配置选项卡" horizontal className="mb-5">
            <div role="tablist" aria-label="专家配置" className="flex w-max gap-1">
                {items.map((item, index) => <Button key={item.value} type="button" role="tab"
                    id={`${id}-${item.value}`} aria-selected={value === item.value} aria-controls={`${id}-panel`}
                    tabIndex={value === item.value ? 0 : -1} variant={value === item.value ? 'secondary' : 'subtle'}
                    onClick={() => onValueChange(item.value)} onKeyDown={event => {
                        let next = index;
                        if (event.key === 'ArrowRight') next = (index + 1) % items.length;
                        else if (event.key === 'ArrowLeft') next = (index - 1 + items.length) % items.length;
                        else if (event.key === 'Home') next = 0;
                        else if (event.key === 'End') next = items.length - 1;
                        else return;
                        event.preventDefault(); onValueChange(items[next].value);
                        document.getElementById(`${id}-${items[next].value}`)?.focus();
                    }}>{item.label}</Button>)}
            </div>
        </ScrollArea>
        <div role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${value}`}>{children}</div>
    </>;
}

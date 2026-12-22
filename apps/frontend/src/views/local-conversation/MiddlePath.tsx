import { useLayoutEffect, useRef, useState } from 'react';

export function fitMiddlePath(path: string, width: number, measure: (text: string) => number): string {
    if (measure(path) <= width) return path;
    const parts = path.split(/[/\\]/);
    const tail = parts.slice(-2).join('/');
    if (parts.length > 2 && measure(`…/${tail}`) <= width) {
        const prefix = path.slice(0, path.length - tail.length);
        let count = prefix.length;
        while (count > 0 && measure(`${prefix.slice(0, count)}…/${tail}`) > width) count--;
        return `${prefix.slice(0, count)}…/${tail}`;
    }
    // A very long filename must also shrink: retain both the path start and file suffix.
    let count = path.length - 1;
    while (count > 0) {
        const head = Math.ceil(count / 2);
        const end = Math.floor(count / 2);
        const candidate = `${path.slice(0, head)}…${end ? path.slice(-end) : ''}`;
        if (measure(candidate) <= width) return candidate;
        count--;
    }
    return '…';
}

export function MiddlePath({ path }: { path: string }) {
    const element = useRef<HTMLSpanElement>(null);
    const [text, setText] = useState(path);
    useLayoutEffect(() => {
        const node = element.current;
        if (!node) return;
        const update = () => {
            if (!node.clientWidth) return;
            const context = document.createElement('canvas').getContext('2d');
            if (!context) return;
            context.font = getComputedStyle(node).font;
            setText(fitMiddlePath(path, node.clientWidth, value => context.measureText(value).width));
        };
        setText(path);
        update();
        const observer = new ResizeObserver(update);
        observer.observe(node);
        return () => observer.disconnect();
    }, [path]);
    return <span ref={element} className="cli-file-name" title={path} aria-label={path}>{text}</span>;
}

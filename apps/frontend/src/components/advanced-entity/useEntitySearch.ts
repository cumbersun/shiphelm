import { useEffect, useRef, useState, type KeyboardEvent } from 'react';

/** Keep editable text separate from the keyword allowed to reach the query. */
export function useEntitySearch(initialKeyword = '') {
    const [keyword, setKeyword] = useState(initialKeyword);
    const [debouncedKeyword, setDebouncedKeyword] = useState(initialKeyword);
    const [composing, setComposing] = useState(false);
    const composingRef = useRef(false);
    const cleared = keyword.trim().length === 0;

    useEffect(() => {
        if (composing) return;
        if (cleared) {
            setDebouncedKeyword('');
            return;
        }
        const timer = window.setTimeout(() => setDebouncedKeyword(keyword), 300);
        return () => window.clearTimeout(timer);
    }, [keyword, composing, cleared]);

    return {
        keyword,
        setKeyword,
        queryKeyword: cleared ? '' : debouncedKeyword,
        ready: !composing && (cleared || keyword === debouncedKeyword),
        composing,
        clear: () => {
            composingRef.current = false;
            setComposing(false);
            setKeyword('');
            setDebouncedKeyword('');
        },
        onCompositionStart: () => {
            composingRef.current = true;
            setComposing(true);
        },
        onCompositionEnd: (value: string) => {
            composingRef.current = false;
            setKeyword(value);
            setComposing(false);
        },
        onKeyDown: (event: KeyboardEvent<HTMLInputElement>) => {
            // keyCode 229 covers Safari's composition-confirmation Enter ordering.
            if (composingRef.current || event.nativeEvent.isComposing || event.keyCode === 229) return;
            if (event.key === 'Enter') {
                event.preventDefault();
                setDebouncedKeyword(keyword);
            }
        },
    };
}

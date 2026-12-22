import {useEffect, useState} from 'react';
/** Follow the actual Console theme, including Codrive's explicit light/dark setting. */
export function useTheme() {
 const read = () => document.documentElement.classList.contains('dark') ? 'dark' : 'light';
 const [resolvedTheme, setTheme] = useState(read);
 useEffect(() => {const observer = new MutationObserver(() => setTheme(read())); observer.observe(document.documentElement,{attributes:true,attributeFilter:['class']}); return () => observer.disconnect();}, []);
 return {resolvedTheme};
}

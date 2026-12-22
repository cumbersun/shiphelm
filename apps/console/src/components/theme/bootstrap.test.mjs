import { describe, it, expect } from 'vitest';
import { JSDOM } from 'jsdom';
import html from '../../../index.html?raw';
describe('Codrive shared theme before first paint',()=>{
    for(const value of ['dark','light','invalid',null]) it(`uses the product preference ${value}, ignoring an old Console override`,()=>{
        const dom=new JSDOM(html,{url:'http://localhost/console/',runScripts:'dangerously',beforeParse(window){
            window.localStorage.setItem('codrive-console-theme',value==='dark'?'light':'dark');
            if(value!==null)window.localStorage.setItem('aicp-theme-mode',value);
        }});
        const expected=value==='dark'?'dark':'light';
        expect(dom.window.document.documentElement.dataset.theme).toBe(expected);
        expect(dom.window.document.documentElement.classList.contains('dark')).toBe(expected==='dark');
        expect(dom.window.document.documentElement.style.colorScheme).toBe(expected);
        expect(dom.window.document.getElementById('root').childElementCount).toBe(0);
        dom.window.close();
    });
    it('has an explicit light shell when storage is unavailable',()=>{
        const dom=new JSDOM(html,{runScripts:'dangerously',beforeParse(window){Object.defineProperty(window,'localStorage',{get(){throw new Error('blocked');}});}});
        expect(dom.window.document.documentElement.dataset.theme).toBe('light');dom.window.close();
    });
});

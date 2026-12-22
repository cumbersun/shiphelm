import { act, renderHook } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { useWorkbenchPreferences, readWorkbenchPreferences, workbenchPreferencesKey } from './workbenchPreferences';

beforeEach(() => localStorage.clear());
it('persists preferences per account and falls back safely on invalid storage', () => {
    const { result, rerender, unmount } = renderHook(({id})=>useWorkbenchPreferences(id),{initialProps:{id:'user-a'}});
    act(()=>result.current[1]({currentStageOnly:true,showCompleted:false,showAllTasks:false}));
    rerender({id:'user-b'});
    expect(result.current[0]).toEqual({currentStageOnly:false,showCompleted:true,showAllTasks:false});
    act(()=>result.current[1]({currentStageOnly:false,showCompleted:false,showAllTasks:false}));
    rerender({id:'user-a'});
    expect(result.current[0]).toEqual({currentStageOnly:true,showCompleted:false,showAllTasks:false});
    unmount();
    expect(readWorkbenchPreferences('user-a')).toEqual({currentStageOnly:true,showCompleted:false,showAllTasks:false});
    localStorage.setItem(workbenchPreferencesKey('user-a'),'{broken');
    expect(readWorkbenchPreferences('user-a')).toEqual({currentStageOnly:false,showCompleted:true,showAllTasks:false});
});

it('ignores the removed test-space preference while preserving the remaining settings', () => {
    localStorage.setItem(workbenchPreferencesKey('legacy-user'), JSON.stringify({ excludeTestSpace: true, currentStageOnly: true, showCompleted: false }));
    expect(readWorkbenchPreferences('legacy-user')).toEqual({ currentStageOnly: true, showCompleted: false, showAllTasks: false });
});

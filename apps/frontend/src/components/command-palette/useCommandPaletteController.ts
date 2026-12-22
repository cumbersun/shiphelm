import { useEffect, useReducer, type Dispatch, type SetStateAction } from 'react';
import {
    readCommandRecents,
    type CommandPaletteItem,
    type CommandSearchScope,
    type ScopedSearchState,
} from './commandPaletteModel';
import type { CommandModeDefinition } from './commandModeModel';

export type CommandPaletteFilter = 'scope' | 'status' | 'priority' | 'person' | null;
export type CommandPalettePerson = { id: string; name: string } | null;
export type CommandPaletteNavigationMethod = 'keyboard' | 'pointer';

interface CommandPaletteControllerState {
    query: string;
    debouncedQuery: string;
    scope: CommandSearchScope | null;
    statuses: string[];
    priorities: string[];
    person: CommandPalettePerson;
    openFilter: CommandPaletteFilter;
    filterIndex: number;
    personQuery: string;
    undoState: ScopedSearchState | null;
    activeIndex: number;
    navigationMethod: CommandPaletteNavigationMethod;
    recents: CommandPaletteItem[];
    commandMode: boolean;
    selectedCommand: CommandModeDefinition | null;
    commandFeedback: string;
    pendingFavoriteKey: string | null;
}

type FieldAction = {
    [Key in keyof CommandPaletteControllerState]: {
        type: 'set';
        key: Key;
        value: SetStateAction<CommandPaletteControllerState[Key]>;
    }
}[keyof CommandPaletteControllerState];

type ControllerAction = FieldAction | {
    type: 'reset';
    recents: CommandPaletteItem[];
};

const initialState: CommandPaletteControllerState = {
    query: '',
    debouncedQuery: '',
    scope: null,
    statuses: [],
    priorities: [],
    person: null,
    openFilter: null,
    filterIndex: 0,
    personQuery: '',
    undoState: null,
    activeIndex: 0,
    navigationMethod: 'keyboard',
    recents: [],
    commandMode: false,
    selectedCommand: null,
    commandFeedback: '',
    pendingFavoriteKey: null,
};

function reducer(state: CommandPaletteControllerState, action: ControllerAction): CommandPaletteControllerState {
    if (action.type === 'reset') {
        return { ...initialState, recents: action.recents };
    }
    const current = state[action.key];
    const value = typeof action.value === 'function'
        ? (action.value as (previous: typeof current) => typeof current)(current)
        : action.value;
    return { ...state, [action.key]: value };
}

export function useCommandPaletteController(open: boolean, userId?: string | null) {
    const [state, dispatch] = useReducer(reducer, initialState);

    useEffect(() => {
        if (!open) return;
        dispatch({
            type: 'reset',
            recents: readCommandRecents(userId),
        });
    }, [open, userId]);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            dispatch({ type: 'set', key: 'debouncedQuery', value: state.query.trim() });
        }, 200);
        return () => window.clearTimeout(timer);
    }, [state.query]);

    const setter = <Key extends keyof CommandPaletteControllerState>(key: Key): Dispatch<SetStateAction<CommandPaletteControllerState[Key]>> => (
        (value) => dispatch({ type: 'set', key, value } as FieldAction)
    );

    return {
        ...state,
        setQuery: setter('query'),
        setDebouncedQuery: setter('debouncedQuery'),
        setScope: setter('scope'),
        setStatuses: setter('statuses'),
        setPriorities: setter('priorities'),
        setPerson: setter('person'),
        setOpenFilter: setter('openFilter'),
        setFilterIndex: setter('filterIndex'),
        setPersonQuery: setter('personQuery'),
        setUndoState: setter('undoState'),
        setActiveIndex: setter('activeIndex'),
        setNavigationMethod: setter('navigationMethod'),
        setRecents: setter('recents'),
        setCommandMode: setter('commandMode'),
        setSelectedCommand: setter('selectedCommand'),
        setCommandFeedback: setter('commandFeedback'),
        setPendingFavoriteKey: setter('pendingFavoriteKey'),
    };
}

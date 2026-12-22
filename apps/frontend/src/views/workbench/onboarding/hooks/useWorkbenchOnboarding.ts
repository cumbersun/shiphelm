import { createContext, useContext } from 'react';
export const WorkbenchOnboardingContext = createContext<{ step: number | null }>({ step: null });
export function useWorkbenchOnboarding() { return useContext(WorkbenchOnboardingContext); }

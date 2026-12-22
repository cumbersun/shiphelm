import { create } from 'zustand';

// Workflow and the sidebar mount their connection dialogs independently.
export const useGatewayDialogCount = create<number>(() => 0);

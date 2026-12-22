import type { ReactNode } from 'react';
import './conversationWelcome.css';

/** Shared conversation introduction; node-specific copy stays with its caller. */
export function ConversationWelcome({ title, description, children }: { title: string; description: string; children?: ReactNode }) {
    return <div className="workspace-conversation-welcome"><h2>{title}</h2><p>{description}</p>{children}</div>;
}

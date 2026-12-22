import { useEffect, useState } from 'react';
import { Skeleton } from '@gate/gate-ui';

/** Match the history list's 28px rows and 4px spacing while titles load. */
export function ConversationListLoading() {
    return <div role="status" aria-label="正在加载会话记录" aria-busy="true" className="cli-history-skeleton">
        <div aria-hidden="true">{['78%', '92%', '62%', '84%', '70%'].map((width, index) =>
            <div className="cli-history-skeleton-row" key={index}><Skeleton w={width} h={13} radius={4} /></div>,
        )}</div>
    </div>;
}

/** Fast requests render no transient hint; slow history reads get neutral placeholders. */
export function ConversationLoading() {
    const [visible, setVisible] = useState(false);
    useEffect(() => {
        const timer = setTimeout(() => setVisible(true), 150);
        return () => clearTimeout(timer);
    }, []);
    return <div className="cli-conversation-loading" aria-busy="true">
        {visible && <div role="status" aria-label="正在加载会话" className="cli-conversation-skeleton">
            <div aria-hidden="true">
                <div className="cli-skeleton-user"><Skeleton w="60%" h={40} radius={16} /></div>
                <Skeleton w="84%" h={13} /><Skeleton w="68%" h={13} /><Skeleton w="42%" h={13} />
            </div>
        </div>}
    </div>;
}

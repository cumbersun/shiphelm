import { Skeleton } from '@gate/gate-ui';
import './executionResourceLoading.css';

/** Reserve the shape of the resource being read; never render interactive placeholders. */
export function ExecutionResourceLoading({ kind = 'tree', label, nested = false }: { kind?: 'tree' | 'changes' | 'materials' | 'hub'; label: string; nested?: boolean }) {
    const widths = nested ? ['68%', '84%', '52%'] : ['72%', '88%', '56%', '80%', '64%'];
    return <div role="status" aria-label={label} aria-busy="true" className={`cli-resource-skeleton cli-resource-skeleton-${kind}`}>
        <div aria-hidden="true">{widths.map((width, index) => <div className="cli-resource-skeleton-row" key={index}>
            <Skeleton w={kind === 'hub' ? 20 : 14} h={kind === 'hub' ? 20 : 14} radius={4} />
            <div className="cli-resource-skeleton-text"><Skeleton w={width} h={13} radius={4} />{kind === 'hub' && <Skeleton w={`${54 + index * 7}%`} h={11} radius={4} />}</div>
            {(kind === 'changes' || kind === 'materials') && <Skeleton w={kind === 'changes' ? 44 : 28} h={12} radius={4} />}
        </div>)}</div>
    </div>;
}

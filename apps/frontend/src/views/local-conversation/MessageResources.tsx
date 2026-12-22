import { ContextResourceChip } from './ContextResourceChip';
import type { Message } from './session';

export function MessageResources({ meta }: { meta: Message['content_meta'] }) {
    if (!meta?.agent && !meta?.skills?.length && !meta?.materials?.length) return null;
    return <div className="cli-message-resources cli-context-chips" role="group" aria-label="本条消息的资源">
        {meta.materials?.map((item) => <ContextResourceChip key={item.id} kind="document" document={item} name={item.name} description={`发送时的资料快照${item.version ? ` · ${item.version}` : ''}`} />)}
        {meta.agent && <ContextResourceChip kind="agent" name={meta.agent.name} />}
        {meta.skills?.map((skill, index) => <ContextResourceChip key={skill.id ?? index} kind="skill" name={skill.name} />)}
    </div>;
}

import { Fragment } from 'react';
import { RequestIcon } from './ExecutionTools';
import type { Message } from './session';

export function positionedMessageSkills(message: Message) {
    const seen = new Set<string>();
    return (message.content_meta?.selection?.skill_mentions ?? []).flatMap((mention) => {
        const skill = message.content_meta?.skills?.find((item) => item.id === mention.skill_id);
        if (!skill || seen.has(mention.skill_id) || !Number.isInteger(mention.offset) || mention.offset < 0 || mention.offset > message.content.length) return [];
        seen.add(mention.skill_id);
        return [{ ...mention, name: skill.name }];
    }).sort((a, b) => a.offset - b.offset);
}

/** Match the plain-text composer, retaining whitespace and UTF-16 insertion offsets. */
export function MessageSkillContent({ message }: { message: Message }) {
    const mentions = positionedMessageSkills(message);
    let cursor = 0;
    return <div className="cli-message-skill-content">{mentions.map((mention) => {
        const before = message.content.slice(cursor, mention.offset);
        cursor = mention.offset;
        return <Fragment key={mention.skill_id}>{before}<span className="cli-message-inline-skill" title={mention.name}><RequestIcon name="skill" />{mention.name}</span></Fragment>;
    })}{message.content.slice(cursor)}</div>;
}

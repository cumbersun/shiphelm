import { expect, test } from 'vitest';
import { createComposerDocument, readComposerDocument } from './composerDocument';
import { selectionPayload } from './RequestContextPicker';

test('roundtrips text, multi-line content and multiple Skill positions without leaking names into text', () => {
    const skills = [{ id: 'one', name: 'First', inlineOffset: 2 }, { id: 'two', name: 'Second', inlineOffset: 5 }];
    const original = { text: '你好\n继续说明', skills };
    expect(readComposerDocument(createComposerDocument(original.text, skills))).toEqual(original);
    expect(selectionPayload({ skills })).toEqual({ skill_ids: ['one', 'two'], skill_mentions: [{ skill_id: 'one', offset: 2 }, { skill_id: 'two', offset: 5 }] });
});
test('legacy draft Skills without positions remain visible at the start', () => {
    const doc = createComposerDocument('草稿', [{ id: 'one', name: 'First' }]);
    expect(doc.firstChild?.type.name).toBe('skill');
    expect(readComposerDocument(doc)).toEqual({ text: '草稿', skills: [{ id: 'one', name: 'First', inlineOffset: 0 }] });
});

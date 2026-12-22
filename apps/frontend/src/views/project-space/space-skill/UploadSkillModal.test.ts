import assert from 'node:assert/strict';
import test from 'node:test';
import JSZip from 'jszip';
import { parseSingleZip, parseSingleMarkdown, resolveUploadedSkillKey, resolveUploadedSkillName } from './skillCreateUpload';

test('turns a direct SKILL.md upload into the zip expected by the create API', async () => {
    const file = new File([
        '---\nname: prd-review\ndescription: Review product requirements\n---\n# PRD Review\n',
    ], 'SKILL.md', { type: 'text/markdown' });

    const item = await parseSingleMarkdown(file);
    const zip = await JSZip.loadAsync(await (item.sourceZipFile as File).arrayBuffer());

    assert.equal(item.parsedSkillKey, 'prd-review');
    assert.equal(item.parsedName, 'prd-review');
    assert.equal(item.parsedDescription, 'Review product requirements');
    assert.match(item.skillContent || '', /# PRD Review/);
    assert.ok(zip.file('prd-review/SKILL.md'));
});

test('rejects direct SKILL.md files larger than 20 MB', async () => {
    const oversized = new File([new Uint8Array(20 * 1024 * 1024 + 1)], 'SKILL.md');
    await assert.rejects(() => parseSingleMarkdown(oversized), /20 MB/);
});

test('keeps skill_key internal while display_name seeds the editable name', async () => {
    const file = new File([
        '---\nname: competitive-research-hankin-01\ndisplay_name: 竞品调研\ndescription: 调研竞品\n---\n# 调研竞品\n',
    ], 'SKILL.md', { type: 'text/markdown' });

    const item = await parseSingleMarkdown(file);
    assert.equal(item.parsedName, '竞品调研');
    const skillKey = resolveUploadedSkillKey(item);
    assert.equal(skillKey, 'competitive-research-hankin-01');
    assert.equal(resolveUploadedSkillName(item, skillKey), '竞品调研');
});

for (const skillPath of ['SKILL.md', 'review/SKILL.md']) {
    test(`preserves the actual archive directory for ${skillPath}`, async () => {
        const zip = new JSZip().file(skillPath, '---\nname: review\ndescription: Review requirements\n---\n# Review');
        const file = new File([await zip.generateAsync({ type: 'arraybuffer' })], 'review.zip');
        const item = await parseSingleZip(file);
        assert.equal(item.skillDir, skillPath === 'SKILL.md' ? '' : 'review');
        assert.equal(item.skillPath, skillPath);
    });
}

const standardSkill = '---\nname: review\ndescription: Review requirements\n---\n# Review\nCheck the requirements.';

test('rejects a direct Markdown file that is not named SKILL.md', async () => {
    await assert.rejects(() => parseSingleMarkdown(new File([standardSkill], 'README.md')), /文件名.*SKILL\.md/);
});

for (const [label, content, message] of [
    ['plain Markdown', '# Just a document', /元信息/],
    ['missing name', '---\ndescription: Review\n---\n# Instructions', /name/],
    ['missing description', '---\nname: review\n---\n# Instructions', /description/],
    ['empty description', '---\nname: review\ndescription: ""\n---\n# Instructions', /description/],
    ['missing instructions', '---\nname: review\ndescription: Review\n---\n', /正文/],
    ['unclosed frontmatter', '---\nname: review\ndescription: Review\n# Instructions', /元信息/],
] as const) {
    test(`rejects ${label} before accepting a direct upload or root ZIP`, async () => {
        await assert.rejects(() => parseSingleMarkdown(new File([content], 'SKILL.md')), message);
        const zip = new JSZip().file('SKILL.md', content);
        const file = new File([await zip.generateAsync({ type: 'arraybuffer' })], 'review.zip');
        await assert.rejects(() => parseSingleZip(file), message);
    });
}

test('accepts BOM, CRLF and multiline descriptions', async () => {
    const content = '\ufeff---\r\nname: review\r\ndescription: |\r\n  Review requirements\r\n---\r\n# Instructions';
    assert.equal((await parseSingleMarkdown(new File([content], 'SKILL.md'))).parsedDescription, 'Review requirements');
});

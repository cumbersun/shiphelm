import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

/**
 * Webhook 页的守卫测试。
 *
 * 钉的都是"人工检查一定会漏"的判据：
 *   1. 源码里不许写死事件名——目录由后端从 events.go 派生下发（A6）；
 *   2. Lark 已在 2026-09-15 整体退场（D21），不许有残留；
 *   3. 新建只要名字和地址（D22），不许把事件勾选塞回创建流程；
 *   4. 编辑必须回填原有地址——这是修过的 bug，加测试防止再犯（D25）。
 */

const VIEW_DIR = join(__dirname);

/**
 * 只看**会被用户看到的代码**，注释先剥掉。
 * 否则"这里不许出现 Lark"那条注释本身就会把自己判红——
 * 守卫要管的是页面行为，不是解释规则的那句话。
 */
function stripComments(text: string): string {
    return text.replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');
}

function readSources(exclude: string[] = []): { file: string; text: string }[] {
    return readdirSync(VIEW_DIR)
        .filter((file) => (file.endsWith('.tsx') || file.endsWith('.ts')) && !file.endsWith('.test.ts'))
        .filter((file) => !exclude.includes(file))
        .map((file) => ({ file, text: stripComments(readFileSync(join(VIEW_DIR, file), 'utf8')) }));
}

describe('Webhook 页的守卫', () => {
    it('我的 Webhook 一行整行可点开编辑', () => {
        // 原来只有 ⋮ 菜单里才有「编辑」，要改订阅事件得先猜到去点那三个点（2026-09-16 反馈）。
        // 钉住三件事：行是可点的、点了走 onEdit、行内的菜单不会顺带触发行点击。
        const list = stripComments(readFileSync(join(VIEW_DIR, 'WebhookList.tsx'), 'utf8'));
        expect(list).toContain('onClick={() => onEdit(item)}');
        expect(list).toMatch(/role="button"/);
        expect(list, '行内菜单要 stopPropagation，否则点 ⋮ 会同时弹出编辑抽屉').toContain('stopPropagation');
    });

    it('事件详情不再用"结构示意"糊弄，而是给逐字段说明', () => {
        // 2026-09-16 反馈：原来抽屉里是一段示意 JSON + 一句「具体字段随对象而变」，
        // 等于让接收方自己猜。现在必须按对象类型给字段字典。
        const drawer = stripComments(readFileSync(join(VIEW_DIR, 'EventDetailDrawer.tsx'), 'utf8'));
        expect(drawer, '不该再出现"结构示意"这种说法').not.toContain('结构示意');
        expect(drawer).toContain('fieldDocsForEvent');
        expect(drawer).toContain('FieldTable');
    });

    it('源码里不出现任何事件类型字面量', () => {
        // 形如 requirement.status_changed / work_item.created 的机器名。
        const eventLiteral = /['"`](requirement|bug|work_item|task|node|artifact|project|space|business)\.[a-z_]+['"`]/;
        // 两个豁免，都不是"页面写死了事件列表"：
        //   DeveloperNotesTab —— 那段 payload 样例是给开发者看的真实报文，出现一个真事件名是应该的；
        //   eventFieldDocs   —— 事件 → 对象类型的映射，是**字段文档**不是事件目录：
        //     页面上展示哪些事件、叫什么名字，仍然全部来自后端 catalog。
        //     "后端加了事件而这里没跟上"由 eventFieldDocs.test.ts 直接解析 events.go 断言 36/36 覆盖，
        //     比这条正则更严：漏一条就红，而不是等用户点开看到空白。
        const offenders = readSources(['DeveloperNotesTab.tsx', 'eventFieldDocs.ts'])
            .filter(({ text }) => eventLiteral.test(text))
            .map(({ file }) => file);
        expect(
            offenders,
            `这些文件里写死了事件名，应当改为从 /api/user-webhooks/catalog 取：${offenders.join(', ')}`,
        ).toEqual([]);
    });

    // 这条守卫原来钉的是 D21「Lark 整体退场」。2026-09-15 的 C′ 修订了那个决定：
    // Lark 作为**输出格式**回来了，但 D21 的内核没变——平台只管推、不替你过滤。
    // 所以守卫要跟着改成钉住新的边界，而不是删掉：把"格式"放回来，
    // 把"接入场景/用途分组/多步向导"继续挡在门外。
    it('Lark 只能以「输出格式」的身份存在，不许变回一套接入场景', () => {
        // 这些词代表被 D21/D22 砍掉的那套东西：按用途分组勾事件、多步向导、
        // 以及"Lark 专属的接入流程"。它们一旦回来，页面就又变成给非开发者的向导了。
        const forbidden = [/用途/, /purpose/i, /wizard/i, /步骤\s*[23]/, /第二步/, /第三步/];
        const offenders = readSources()
            .filter(({ text }) => forbidden.some((pattern) => pattern.test(text)))
            .map(({ file }) => file);
        expect(offenders, `这些文件把 Lark 又做成了一套接入场景：${offenders.join(', ')}`).toEqual([]);
    });

    it('输出格式只有两种，且默认是原始 JSON', () => {
        const copySource = stripComments(readFileSync(join(VIEW_DIR, 'webhookCopy.ts'), 'utf8'));
        // 格式是"包装"，不是"过滤"：多一种格式就要多一份变换与成功判据，
        // 不能随手加。真要加，先想清楚它的 JudgeBody 判据是什么。
        expect(copySource).toContain('FORMAT_OPTIONS');
        const formats = [...copySource.matchAll(/^\s{4}(raw|lark):/gm)].map((m) => m[1]);
        expect(formats, '输出格式的种类变了，先确认每一种都有对应的成功判据').toEqual(['raw', 'lark']);
    });

    it('新建对话框只要名字和地址，不含事件勾选', () => {
        const dialog = stripComments(readFileSync(join(VIEW_DIR, 'CreateWebhookDialog.tsx'), 'utf8'));
        expect(dialog).toContain('NAME_LABEL');
        expect(dialog).toContain('URL_LABEL');
        // 事件勾选属于编辑抽屉，塞回创建流程就违背 D22。
        expect(dialog).not.toContain('Checkbox');
        expect(dialog).not.toContain('events');
    });

    it('编辑抽屉回填原有的名字与地址', () => {
        const drawer = stripComments(readFileSync(join(VIEW_DIR, 'WebhookEditDrawer.tsx'), 'utf8'));
        // 这是 2026-09-15 修掉的那个 bug：旧代码写的是 setUrl('')，
        // 一点编辑地址就空了，看上去跟新建一样。
        expect(drawer).toContain('setUrl(item.url)');
        expect(drawer).toContain('setName(item.name)');
        expect(drawer).not.toMatch(/setUrl\(\s*['"`]\s*['"`]\s*\)/);
    });

    it('事件订阅数的说法带单位，不是一个裸比例', () => {
        const copyText = readFileSync(join(VIEW_DIR, 'webhookCopy.ts'), 'utf8');
        // Q6 明确要求"让人一眼就明白数字的意思"：光一个 0/36 谁也看不懂。
        expect(copyText).toContain('未订阅事件');
        expect(copyText).toContain('事件');
    });

    it('入口与页面标题保留 Webhook 这个词', () => {
        const copyText = readFileSync(join(VIEW_DIR, 'webhookCopy.ts'), 'utf8');
        expect(copyText).toContain("WEBHOOK_PAGE_TITLE = 'Webhook'");
        const page = readFileSync(join(VIEW_DIR, 'WebhooksPage.tsx'), 'utf8');
        expect(page).toContain('WEBHOOK_PAGE_TITLE');
    });
});

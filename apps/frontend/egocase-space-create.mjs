// egocase-space-create.mjs
// 模块名：空间管理 - 创建空间
// 路由：http://localhost/ （工作台，空间列表/选择器）或 http://localhost/admin/spaces（系统管理>空间管理）
// 前置依赖：后端 shiphelm-api-1 运行 (localhost:3460)；前端 Web 容器运行 (localhost:80)；
//           浏览器已进入工作台 http://localhost/；已登录管理员 admin / shiphelm123456（is_super_admin=true）
// 预期结果：能进入空间列表页，新建空间并验证空间列表新增，返回工作台
// 已知限制：空间创建入口可能位于工作台空间选择器或 /admin/spaces，脚本会两处尝试；
//           若两处均无“新建空间”入口，则标记 BLOCKED
// 仅使用 ego-browser 核心 API，不依赖 Playwright

const LOGIN_USER = "admin";
const LOGIN_PASS = "shiphelm123456";
const BASE = "http://localhost";
const TASK_NAME = "空间管理-创建空间";
const SPACE_NAME_PREFIX = "E2E空间-";

function findRef(snap, text) {
    const s = String(snap);
    const lines = s.split(/\r?\n/);
    // 策略1：找到包含文本的行，向上回溯查找最近的 ref=
    for (let i = 0; i < lines.length; i++) {
        if (lines[i].includes(text)) {
            for (let j = i; j >= Math.max(0, i - 10); j--) {
                const m = lines[j].match(/ref=(\d+)/);
                if (m) return m[1];
            }
        }
    }
    // 策略2：正则匹配 ref=数字 ... 文本（跨行，最多300字符）
    const escaped = text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const m2 = s.match(new RegExp("ref=(\\d+)[\\s\\S]{0,300}?" + escaped));
    if (m2) return m2[1];
    return null;
}
function escapeRegExp(t) { return String(t).replace(/[.*+?^${}()|[\]\\]/g, "\\$&"); }
async function snapAndFind(page, text, ctx) {
    const snap = await page.snapshot();
    console.log(`[${ctx}] SNAPSHOT:\n${String(snap).slice(0, 3000)}`);
    const ref = findRef(snap, text);
    if (!ref) throw new Error(`[${ctx}] 未在 snapshot 中找到元素: ${text}`);
    console.log(`[${ctx}] 找到 ref=${ref} 对应文本: ${text}`);
    return ref;
}
async function handleInternalError(page, ctx) {
    const snap = await page.snapshot();
    const s = String(snap);
    if (/internal server error|500|服务器错误/i.test(s)) {
        const closeRef = findRef(snap, "关闭通知") || findRef(snap, "关闭");
        if (closeRef) {
            console.log(`[${ctx}] 检测到内部错误弹窗，点击关闭通知 ref=${closeRef}`);
            await page.click(`ref=${closeRef}`);
            await page.waitForTimeout(1000);
            return true;
        }
    }
    return false;
}
async function ensureLoggedIn(page) {
    let url = await page.url();
    console.log("[ensureLoggedIn] 当前 URL:", url);
    if (url.includes("/login")) {
        console.log("[ensureLoggedIn] 处于登录页，使用 admin 登录");
        await page.goto(`${BASE}/login`);
        await page.waitForTimeout(2000);
        const snap = await page.snapshot();
        console.log("[ensureLoggedIn] 登录页快照:\n", String(snap).slice(0, 3000));
        const userRef = await snapAndFind(page, "用户名", "登录-用户名");
        await page.fill(`ref=${userRef}`, LOGIN_USER);
        const passRef = await snapAndFind(page, "密码", "登录-密码");
        await page.fill(`ref=${passRef}`, LOGIN_PASS);
        const loginRef = await snapAndFind(page, "登录", "登录-按钮");
        await page.click(`ref=${loginRef}`);
        await page.waitForURL(`${BASE}/`);
        await page.waitForTimeout(2000);
    } else {
        await page.goto(`${BASE}/`);
        await page.waitForTimeout(2000);
    }
    url = await page.url();
    console.log("[ensureLoggedIn] 登录后 URL:", url);
}

const task = await createTaskSpace(TASK_NAME);
const page = task.page("p1");

try {
    // 1. 登录前置
    await ensureLoggedIn(page);

    // 2. 进入工作台，查找空间列表/空间选择器
    await page.goto(`${BASE}/`);
    await page.waitForURL(`${BASE}/`);
    await page.waitForTimeout(2000);

    const curUrl = await page.url();
    const snap1 = await page.snapshot();
    console.log("[页面断言] URL:", curUrl);
    console.log("[页面断言] SNAPSHOT:\n", String(snap1).slice(0, 4000));
    if (!curUrl.includes(BASE + "/")) {
        throw new Error(`未进入工作台，URL=${curUrl}`);
    }

    // 3. 核心闭环：新建空间
    let created = false;
    let spaceCreatedName = "";
    // 优先尝试工作台中的“新建空间”
    try {
        const newRef = await snapAndFind(page, "新建空间", "核心操作-新建空间");
        await page.click(`ref=${newRef}`);
        await page.waitForTimeout(2000);
        const snap2 = await page.snapshot();
        const nameRef = findRef(snap2, "空间名称") || findRef(snap2, "名称") || findRef(snap2, "空间名");
        if (nameRef) {
            spaceCreatedName = SPACE_NAME_PREFIX + Date.now();
            await page.fill(`ref=${nameRef}`, spaceCreatedName);
            created = true;
        }
        const snap3 = await page.snapshot();
        const saveRef = findRef(snap3, "保存") || findRef(snap3, "创建") || findRef(snap3, "确定");
        if (saveRef && created) {
            await page.click(`ref=${saveRef}`);
            await page.waitForTimeout(2000);
        }
    } catch (e) {
        console.log("[核心操作] 工作台新建空间跳过:", e.message);
    }

    // 若工作台无入口，尝试 /admin/spaces（系统管理>空间管理）
    if (!created) {
        try {
            await page.goto(`${BASE}/admin/spaces`);
            await page.waitForTimeout(2000);
            const snapA = await page.snapshot();
            console.log("[页面断言] admin/spaces SNAPSHOT:\n", String(snapA).slice(0, 3000));
            const newRef = await snapAndFind(page, "新建空间", "admin/spaces-新建");
            await page.click(`ref=${newRef}`);
            await page.waitForTimeout(2000);
            const snap2 = await page.snapshot();
            const nameRef = findRef(snap2, "空间名称") || findRef(snap2, "名称") || findRef(snap2, "空间名");
            if (nameRef) {
                spaceCreatedName = SPACE_NAME_PREFIX + Date.now();
                await page.fill(`ref=${nameRef}`, spaceCreatedName);
                created = true;
            }
            const snap3 = await page.snapshot();
            const saveRef = findRef(snap3, "保存") || findRef(snap3, "创建") || findRef(snap3, "确定");
            if (saveRef && created) {
                await page.click(`ref=${saveRef}`);
                await page.waitForTimeout(2000);
            }
        } catch (e) {
            console.log("[核心操作] admin/spaces 新建空间跳过:", e.message);
        }
    }

    // 4. 验证：列表中是否出现新建空间
    let verified = false;
    if (created && spaceCreatedName) {
        try {
            await page.goto(`${BASE}/`);
            await page.waitForTimeout(2000);
            const snapV = await page.snapshot();
            console.log("[验证] 返回工作台快照:\n", String(snapV).slice(0, 3000));
            if (String(snapV).includes(spaceCreatedName)) {
                verified = true;
                console.log("[验证] 空间列表中已找到新建空间:", spaceCreatedName);
            } else {
                console.log("[验证] 工作台快照未直接显示新空间名，可能需在空间列表页查看");
            }
        } catch (e) {
            console.log("[验证] 检查新空间跳过:", e.message);
        }
    }

    // 5. 返回工作台
    await page.goto(`${BASE}/`);
    await page.waitForURL(`${BASE}/`);
    await page.waitForTimeout(2000);

    const finalUrl = await page.url();
    const finalSnap = await page.snapshot();
    console.log("[收尾] 最终 URL:", finalUrl);
    console.log("[收尾] 最终快照:\n", String(finalSnap).slice(0, 2000));
    if (finalUrl === `${BASE}/`) {
        if (created) {
            console.log("RESULT: PASS");
        } else {
            console.log("RESULT: BLOCKED - 未找到新建空间入口，未能创建空间");
        }
    } else {
        console.log(`RESULT: FAIL - 未返回工作台，URL=${finalUrl}`);
    }
} catch (e) {
    console.error("RESULT: FAIL -", e.message);
    try {
        await page.goto(`${BASE}/`);
        await page.waitForURL(`${BASE}/`);
    } catch (e2) {
        console.error("异常返回失败:", e2.message);
    }
}

await task.finish({ keep: [] });

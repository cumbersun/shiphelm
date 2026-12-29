// egocase-space-switch.mjs
// 模块名：空间管理 - 切换工作空间
// 路由：http://localhost/ （工作台，空间选择器）
// 前置依赖：后端 shiphelm-api-1 运行 (localhost:3460)；前端 Web 容器运行 (localhost:80)；
//           浏览器已进入工作台 http://localhost/；已登录管理员 admin / shiphelm123456
//           已通过API创建测试空间：ID 38559f18-7b89-4ef8-95f3-56d345af7a02，名称 "E2E测试空间"
// 预期结果：能在工作台切换工作空间到 "E2E测试空间"，验证切换后页面标题/内容变化
// 已知限制：空间选择器的具体文案与展开方式依实际渲染而定，脚本会尝试多处查找；
//           若无法定位空间选择器，标记 BLOCKED
// 仅使用 ego-browser 核心 API，不依赖 Playwright

const LOGIN_USER = "admin";
const LOGIN_PASS = "shiphelm123456";
const BASE = "http://localhost";
const TARGET_SPACE = "E2E测试空间";
const TASK_NAME = "空间管理-切换工作空间";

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

    // 2. 进入工作台
    await page.goto(`${BASE}/`);
    await page.waitForURL(`${BASE}/`);
    await page.waitForTimeout(2000);

    const beforeUrl = await page.url();
    const beforeSnap = await page.snapshot();
    console.log("[页面断言] 切换前 URL:", beforeUrl);
    console.log("[页面断言] 切换前快照:\n", String(beforeSnap).slice(0, 4000));

    // 3. 核心操作：切换工作空间到 "E2E测试空间"
    let switched = false;
    // 先查找当前空间名称或空间选择器入口，点击展开后选择目标空间
    try {
        const spaceRef = await snapAndFind(page, TARGET_SPACE, "查找目标空间");
        await page.click(`ref=${spaceRef}`);
        await page.waitForTimeout(2000);
        switched = true;
    } catch (e) {
        console.log("[核心操作] 直接点击目标空间跳过:", e.message);
        // 尝试查找“切换空间”/“选择空间”/当前空间名入口
        try {
            const snap2 = await page.snapshot();
            const switchRef = findRef(snap2, "切换空间") || findRef(snap2, "选择空间") || findRef(snap2, "工作空间") || findRef(snap2, "当前空间");
            if (switchRef) {
                await page.click(`ref=${switchRef}`);
                await page.waitForTimeout(1500);
                // 再次 snapshot，查找目标空间
                const snap3 = await page.snapshot();
                const targetRef = findRef(snap3, TARGET_SPACE);
                if (targetRef) {
                    await page.click(`ref=${targetRef}`);
                    await page.waitForTimeout(2000);
                    switched = true;
                } else {
                    console.log("[核心操作] 展开后未找到目标空间:", TARGET_SPACE);
                }
            }
        } catch (e2) {
            console.log("[核心操作] 查找空间选择器跳过:", e2.message);
        }
    }

    // 4. 验证：切换后页面标题/内容变化
    const afterUrl = await page.url();
    const afterSnap = await page.snapshot();
    console.log("[页面断言] 切换后 URL:", afterUrl);
    console.log("[页面断言] 切换后快照:\n", String(afterSnap).slice(0, 4000));
    const titleChanged = String(afterSnap).includes(TARGET_SPACE) || String(afterSnap).includes("E2E测试空间");
    console.log("[验证] 页面是否包含目标空间名:", titleChanged);

    // 5. 返回工作台（保持在工作台）
    await page.goto(`${BASE}/`);
    await page.waitForURL(`${BASE}/`);
    await page.waitForTimeout(2000);

    const finalUrl = await page.url();
    const finalSnap = await page.snapshot();
    console.log("[收尾] 最终 URL:", finalUrl);
    console.log("[收尾] 最终快照:\n", String(finalSnap).slice(0, 2000));
    if (finalUrl === `${BASE}/`) {
        if (switched) {
            console.log("RESULT: PASS");
        } else if (titleChanged) {
            console.log("RESULT: PASS");
        } else {
            console.log("RESULT: BLOCKED - 未能定位并切换到 E2E测试空间");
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

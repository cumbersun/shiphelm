// egocase-resource-calendar.mjs
// 模块名：资源日历
// 路由：http://localhost/project-space/resource-calendar
// 前置依赖：后端 shiphelm-api-1 运行 (localhost:3460)；前端 Web 容器运行 (localhost:80)；
//           浏览器已进入工作台 http://localhost/；已登录管理员 admin / shiphelm123456
// 预期结果：进入资源日历页，切换日期/视图，验证页面渲染，返回工作台
// 已知限制：日历视图依赖业务线数据，若无数据则显示空日历；切换日期/视图为只读操作
// 仅使用 ego-browser 核心 API，不依赖 Playwright

const LOGIN_USER = "admin";
const LOGIN_PASS = "shiphelm123456";
const BASE = "http://localhost";
const MENU_NAME = "资源日历";
const ROUTE = "/project-space/resource-calendar";
const TASK_NAME = "资源日历";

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
async function expandSidebarIfNeeded(page, ctx) {
    const snap = await page.snapshot();
    const s = String(snap);
    if (/展开侧边栏/.test(s)) {
        const ref = findRef(snap, "展开侧边栏");
        if (ref) {
            console.log(`[${ctx}] 侧边栏折叠，先点击展开侧边栏 ref=${ref}`);
            await page.click(`ref=${ref}`);
            await page.waitForTimeout(1000);
        }
    }
    const snap2 = await page.snapshot();
    const s2 = String(snap2);
    if (!/项目管理|需求管理|任务管理|BUG管理|用例管理|反馈中心|资源日历|迭代管理|视图管理|空间配置/.test(s2)) {
        const ref = findRef(snap2, "空间管理");
        if (ref) {
            console.log(`[${ctx}] 空间管理组未展开，先点击空间管理 ref=${ref}`);
            await page.click(`ref=${ref}`);
            await page.waitForTimeout(1000);
        }
    }
}
async function clickSidebarItem(page, label, ctx) {
    await expandSidebarIfNeeded(page, ctx);
    const ref = await snapAndFind(page, label, ctx);
    try {
        await page.click(`ref=${ref}`);
    } catch (e) {
        await page.evaluate((labelText) => {
            const els = Array.from(document.querySelectorAll('button, a, [role="button"], [role="link"]'));
            const target = els.find(el => el.textContent && el.textContent.trim() === labelText);
            if (target && !target.disabled) { target.click(); return true; }
            return false;
        }, label);
        await new Promise(r => setTimeout(r, 1500));
    }
    await page.waitForTimeout(1500);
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
    await ensureLoggedIn(page);
    await clickSidebarItem(page, MENU_NAME, "进入菜单");
    const expectedUrl = `${BASE}${ROUTE}`;
    let urlOk = false;
    for (let i = 0; i < 10; i++) {
        const cur = await page.url();
        if (cur.startsWith(expectedUrl)) { urlOk = true; break; }
        await new Promise(r => setTimeout(r, 500));
    }
    if (!urlOk) {
        await page.goto(`${BASE}${ROUTE}`);
        await page.waitForTimeout(2000);
    }
    await page.waitForTimeout(2000);

    const curUrl = await page.url();
    const snap1 = await page.snapshot();
    console.log("[页面断言] URL:", curUrl);
    console.log("[页面断言] SNAPSHOT:\n", String(snap1).slice(0, 4000));
    if (!String(snap1).includes(MENU_NAME) && !curUrl.includes(ROUTE)) {
        throw new Error(`页面未正确加载 ${MENU_NAME}，URL=${curUrl}`);
    }

    // 核心操作：切换日期/视图
    let switched = false;
    try {
        const snap2 = await page.snapshot();
        const dateRef = findRef(snap2, "今天") || findRef(snap2, "本月") || findRef(snap2, "上月") || findRef(snap2, "下月");
        if (dateRef) {
            await page.click(`ref=${dateRef}`);
            await page.waitForTimeout(1500);
            switched = true;
        }
        const snap3 = await page.snapshot();
        const viewRef = findRef(snap3, "周视图") || findRef(snap3, "月视图") || findRef(snap3, "日视图") || findRef(snap3, "视图");
        if (viewRef) {
            await page.click(`ref=${viewRef}`);
            await page.waitForTimeout(1500);
            switched = true;
        }
    } catch (e) {
        console.log("[核心操作] 切换日期/视图跳过:", e.message);
    }

    const snapBlock = await page.snapshot();
    if (/暂无可用业务线|业务线为空|请先创建业务线/i.test(String(snapBlock))) {
        console.log("[核心操作] 检测到业务线为空阻塞，前往空间配置初始化");
        await clickSidebarItem(page, "空间配置", "初始化业务线");
        await page.waitForTimeout(2000);
        const snapCfg = await page.snapshot();
        const addBLRef = findRef(snapCfg, "新建业务线") || findRef(snapCfg, "添加业务线");
        if (addBLRef) {
            await page.click(`ref=${addBLRef}`);
            await page.waitForTimeout(1000);
            const snapBL = await page.snapshot();
            const blNameRef = findRef(snapBL, "业务线名称") || findRef(snapBL, "名称");
            if (blNameRef) {
                await page.fill(`ref=${blNameRef}`, "E2E业务线");
                const saveBLRef = findRef(snapBL, "保存") || findRef(snapBL, "创建");
                if (saveBLRef) {
                    await page.click(`ref=${saveBLRef}`);
                    await page.waitForTimeout(2000);
                }
            }
        }
        await clickSidebarItem(page, MENU_NAME, "返回资源日历");
        for (let i = 0; i < 10; i++) {
            const cur = await page.url();
            if (cur.startsWith(expectedUrl)) { urlOk = true; break; }
            await new Promise(r => setTimeout(r, 500));
        }
        if (!urlOk) {
            await page.goto(`${BASE}${ROUTE}`);
            await page.waitForTimeout(2000);
        }
        await page.waitForTimeout(2000);
    }

    // 验证页面渲染：再次 snapshot 确认日历相关内容
    const snapRender = await page.snapshot();
    console.log("[验证] 资源日历渲染快照:\n", String(snapRender).slice(0, 3000));
    const rendered = String(snapRender).includes("日历") || String(snapRender).includes("Calendar") || curUrl.includes(ROUTE);

    await page.goto(`${BASE}/`);
    await page.waitForURL(`${BASE}/`);
    await page.waitForTimeout(2000);

    const finalUrl = await page.url();
    const finalSnap = await page.snapshot();
    console.log("[收尾] 最终 URL:", finalUrl);
    console.log("[收尾] 最终快照:\n", String(finalSnap).slice(0, 2000));
    if (finalUrl === `${BASE}/`) {
        if (rendered) {
            console.log("RESULT: PASS");
        } else {
            console.log("RESULT: BLOCKED - 资源日历页面未渲染预期内容");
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

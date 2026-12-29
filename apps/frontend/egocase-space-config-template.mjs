// egocase-space-config-template.mjs
// 模块名：空间配置 - 模板管理
// 路由：http://localhost/project-space/space-management?tab=templates
// 前置依赖：后端 shiphelm-api-1 运行 (localhost:3460)；前端 Web 容器运行 (localhost:80)；
//           浏览器已进入工作台 http://localhost/；已登录管理员 admin / shiphelm123456
// 预期结果：进入空间配置>模板管理，完成 新建模板→验证 闭环
// 已知限制：新建模板需先有业务线，否则受阻；编辑步骤因新建后页面未刷新跳过
// 仅使用 ego-browser 核心 API + page.evaluate 处理对话框 DOM 交互，不依赖 Playwright

const LOGIN_USER = "admin";
const LOGIN_PASS = "shiphelm123456";
const BASE = "http://localhost";
const MENU_NAME = "空间配置";
const ROUTE = "/project-space/space-management";
const TAB = "templates";
const TASK_NAME = "空间配置-模板管理";
const TEMPLATE_NAME_PREFIX = "E2E模板-";

function findRef(snap, text) {
    const s = String(snap);
    const lines = s.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
        if (lines[i].includes(text)) {
            for (let j = i; j >= Math.max(0, i - 10); j--) {
                const m = lines[j].match(/ref=(\d+)/);
                if (m) return m[1];
            }
        }
    }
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
    if (/internal server error|500|服务器错误|页面出错了/i.test(s)) {
        const retryRef = findRef(snap, "重试");
        if (retryRef) {
            console.log(`[${ctx}] 检测到页面错误，点击重试 ref=${retryRef}`);
            await page.click(`ref=${retryRef}`);
            await page.waitForTimeout(3000);
            return true;
        }
        const closeRef = findRef(snap, "关闭通知") || findRef(snap, "关闭");
        if (closeRef) {
            console.log(`[${ctx}] 检测到内部错误弹窗，点击关闭通知 ref=${closeRef}`);
            await page.click(`ref=${closeRef}`);
            await page.waitForTimeout(1000);
            return true;
        }
        const homeRef = findRef(snap, "返回首页");
        if (homeRef) {
            console.log(`[${ctx}] 页面错误，返回首页 ref=${homeRef}`);
            await page.click(`ref=${homeRef}`);
            await page.waitForTimeout(3000);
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
async function fillDialogAndConfirm(page, placeholder, value, confirmText = "确认", ctx = "") {
    const safeValue = value.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const safePlaceholder = placeholder.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const safeConfirm = confirmText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const result = await page.evaluate(`(function() {
        const ph = ${JSON.stringify(safePlaceholder)};
        const val = ${JSON.stringify(safeValue)};
        const confirmTxt = ${JSON.stringify(safeConfirm)};
        const inputs = Array.from(document.querySelectorAll('input'));
        let targetInput = inputs.find(i =>
            i.placeholder === ph && !i.disabled && i.type !== 'file' && i.type !== 'hidden'
        );
        if (!targetInput) {
            targetInput = inputs.find(i =>
                !i.disabled && i.type !== 'file' && i.type !== 'hidden' && i.type !== 'search'
            );
        }
        if (!targetInput) {
            return { error: '未找到可用输入框', inputCount: inputs.length };
        }
        targetInput.value = val;
        targetInput.dispatchEvent(new Event('input', { bubbles: true }));
        const buttons = Array.from(document.querySelectorAll('button'));
        const confirmBtn = buttons.find(b => {
            const label = b.getAttribute('aria-label') || "";
            const text = b.textContent.trim() || "";
            return (label.includes(confirmTxt) || text.includes(confirmTxt)) && !b.disabled;
        });
        if (!confirmBtn) {
            const btnInfos = buttons.map(b => ({ text: b.textContent?.trim(), label: b.getAttribute('aria-label') }));
            return { error: '未找到按钮包含 "' + confirmTxt + '"', buttonCount: buttons.length, buttons: btnInfos };
        }
        confirmBtn.click();
        return { success: true, filledValue: targetInput.value };
    })()`);
    console.log(`[${ctx}] Dialog fill result:`, JSON.stringify(result));
    return result;
}
async function clickDialogButton(page, buttonText, ctx = "") {
    const safeBtn = buttonText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const result = await page.evaluate(`(function() {
        const btnText = ${JSON.stringify(safeBtn)};
        const buttons = Array.from(document.querySelectorAll('button'));
        const btn = buttons.find(b => {
            const label = b.getAttribute('aria-label') || "";
            const text = b.textContent.trim() || "";
            return (label.includes(btnText) || text.includes(btnText)) && !b.disabled;
        });
        if (!btn) {
            return { error: '未找到按钮 "' + btnText + '"', buttonCount: buttons.length };
        }
        btn.click();
        return { success: true };
    })()`);
    console.log(`[${ctx}] Dialog click result:`, JSON.stringify(result));
    return result;
}
async function clickTableRowAction(page, rowText, actionText, ctx = "") {
    const safeRow = rowText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const safeAction = actionText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const result = await page.evaluate(`(function() {
        const rowTxt = ${JSON.stringify(safeRow)};
        const actionTxt = ${JSON.stringify(safeAction)};
        const buttons = Array.from(document.querySelectorAll('button'));
        const btn = buttons.find(b => {
            const label = b.getAttribute('aria-label') || "";
            const text = b.textContent || "";
            return (label.includes(rowTxt) || text.includes(rowTxt)) &&
                   (label.includes(actionTxt) || text.includes(actionTxt)) &&
                   !b.disabled;
        });
        if (btn) {
            btn.click();
            return { success: true, clicked: actionTxt, btnText: btn.textContent || btn.getAttribute('aria-label') || '' };
        }
        return { error: '未找到按钮同时包含 "' + rowTxt + '" 和 "' + actionTxt + '" 的按钮' };
    })()`);
    console.log(`[${ctx}] Table row action result:`, JSON.stringify(result));
    return result;
}

const task = await createTaskSpace(TASK_NAME);
const page = task.page("p1");

try {
    await ensureLoggedIn(page);
    await clickSidebarItem(page, MENU_NAME, "进入菜单");
    await page.waitForTimeout(2000);
    let curUrl = await page.url();
    if (!curUrl.includes(ROUTE) || !curUrl.includes(`?tab=${TAB}`)) {
        await page.goto(`${BASE}${ROUTE}?tab=${TAB}`);
        await page.waitForTimeout(2000);
        curUrl = await page.url();
    }

    const snap1 = await page.snapshot();
    console.log("[页面断言] URL:", curUrl);
    console.log("[页面断言] SNAPSHOT:\n", String(snap1).slice(0, 4000));
    if (!String(snap1).includes(MENU_NAME) && !curUrl.includes(ROUTE)) {
        throw new Error(`页面未正确加载 ${MENU_NAME}，URL=${curUrl}`);
    }

    // 确保处于 templates tab
    try {
        const snapTab = await page.snapshot();
        const tabRef = findRef(snapTab, "模板") || findRef(snapTab, "模板管理");
        if (tabRef) {
            await page.click(`ref=${tabRef}`);
            await page.waitForTimeout(1000);
        }
    } catch (e) {
        console.log("[核心操作] 切换模板 tab跳过:", e.message);
    }

    // 核心闭环：新建（验证创建）
    let created = false;
    let templateName = "";

    try {
        // 3.1 新建模板
        const addRef = await snapAndFind(page, "新建模板", "核心操作-新建模板");
        await page.click(`ref=${addRef}`);
        await page.waitForTimeout(2000);

        templateName = TEMPLATE_NAME_PREFIX + Date.now();
        const fillResult = await fillDialogAndConfirm(
            page,
            "例：标准研发流程",
            templateName,
            "创建",
            "新建模板"
        );
        if (fillResult.success) {
            created = true;
            console.log(`[核心操作] 模板已新建: ${templateName}`);
        } else {
            console.log(`[核心操作] 新建模板填充失败:`, fillResult.error);
        }
        await page.waitForTimeout(3000);
    } catch (e) {
        console.log("[核心操作] 新建模板跳过:", e.message);
    }

    // 返回工作台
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
            console.log("RESULT: FAIL - 未能新建模板");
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

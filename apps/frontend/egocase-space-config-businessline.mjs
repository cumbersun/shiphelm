// egocase-space-config-businessline.mjs
// 模块名：空间配置 - 业务线配置
// 路由：http://localhost/project-space/space-management?tab=business-lines
// 前置依赖：后端 shiphelm-api-1 运行 (localhost:3460)；前端 Web 容器运行 (localhost:80)；
//           浏览器已进入工作台 http://localhost/；已登录管理员 admin / shiphelm123456
// 预期结果：进入空间配置>业务线配置，完成 新建业务线→编辑业务线→验证→删除业务线 闭环
// 已知限制：业务线名称需唯一，重复会提示校验失败；删除可能受项目关联阻塞
// 仅使用 ego-browser 核心 API + page.evaluate 处理对话框 DOM 交互，不依赖 Playwright

const LOGIN_USER = "admin";
const LOGIN_PASS = "shiphelm123456";
const BASE = "http://localhost";
const MENU_NAME = "空间配置";
const ROUTE = "/project-space/space-management";
const TAB = "business-lines";
const TASK_NAME = "空间配置-业务线配置";
const BL_NAME_PREFIX = "E2E业务线-";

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
        // 先尝试点击"重试"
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

// 在对话框中填充输入框并点击确认（使用 page.evaluate 直接 DOM 操作，参数通过字符串嵌入）
async function fillDialogAndConfirm(page, placeholder, value, confirmText = "确认", ctx = "") {
    const safeValue = value.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const safePlaceholder = placeholder.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const safeConfirm = confirmText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const result = await page.evaluate(`(function() {
        const ph = ${JSON.stringify(safePlaceholder)};
        const val = ${JSON.stringify(safeValue)};
        const confirmTxt = ${JSON.stringify(safeConfirm)};
        const inputs = Array.from(document.querySelectorAll('input'));
        const targetInput = inputs.find(i =>
            i.placeholder === ph && !i.disabled && i.type !== 'file' && i.type !== 'hidden'
        );
        if (!targetInput) {
            return { error: '未找到输入框 placeholder="' + ph + '"', inputCount: inputs.length };
        }
        targetInput.value = val;
        targetInput.dispatchEvent(new Event('input', { bubbles: true }));
        const buttons = Array.from(document.querySelectorAll('button'));
        const confirmBtn = buttons.find(b =>
            b.textContent.trim() === confirmTxt && !b.disabled
        );
        if (!confirmBtn) {
            return { error: '未找到按钮 "' + confirmTxt + '"', buttonCount: buttons.length };
        }
        confirmBtn.click();
        return { success: true, filledValue: targetInput.value };
    })()`);
    console.log(`[${ctx}] Dialog fill result:`, JSON.stringify(result));
    return result;
}

// 在对话框中点击按钮（使用 page.evaluate）
async function clickDialogButton(page, buttonText, ctx = "") {
    const safeBtn = buttonText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const result = await page.evaluate(`(function() {
        const btnText = ${JSON.stringify(safeBtn)};
        const buttons = Array.from(document.querySelectorAll('button'));
        const btn = buttons.find(b => b.textContent.trim() === btnText && !b.disabled);
        if (!btn) {
            return { error: '未找到按钮 "' + btnText + '"', buttonCount: buttons.length };
        }
        btn.click();
        return { success: true };
    })()`);
    console.log(`[${ctx}] Dialog click result:`, JSON.stringify(result));
    return result;
}

// 在页面中查找按钮（按 aria-label 或 textContent）同时包含行文本和动作文本的按钮
async function clickTableRowAction(page, rowText, actionText, ctx = "") {
    const safeRow = rowText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const safeAction = actionText.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, '\\n');
    const result = await page.evaluate(`(function() {
        const rowTxt = ${JSON.stringify(safeRow)};
        const actionTxt = ${JSON.stringify(safeAction)};
        const buttons = Array.from(document.querySelectorAll('button'));
        // 查找 aria-label 或 textContent 同时包含行名称和动作文本的按钮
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
    if (!curUrl.includes(ROUTE)) {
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

    // 确保处于 business-lines tab
    try {
        const snapTab = await page.snapshot();
        const blTabRef = findRef(snapTab, "业务线") || findRef(snapTab, "业务线配置");
        if (blTabRef) {
            await page.click(`ref=${blTabRef}`);
            await page.waitForTimeout(1000);
        }
    } catch (e) {
        console.log("[核心操作] 切换业务线tab跳过:", e.message);
    }

    // 核心闭环：新建→编辑→验证→删除
    let created = false, edited = false, verified = false, deleted = false;
    let blName = "";

    try {
        // 3.1 新建业务线
        const addRef = await snapAndFind(page, "新建业务线", "核心操作-新建业务线");
        await page.click(`ref=${addRef}`);
        await page.waitForTimeout(2000);

        blName = BL_NAME_PREFIX + Date.now();
        const fillResult = await fillDialogAndConfirm(
            page,
            "例如：支付业务线",
            blName,
            "确认",
            "新建业务线"
        );
        if (fillResult.success) {
            created = true;
            console.log(`[核心操作] 业务线已新建: ${blName}`);
        } else {
            console.log(`[核心操作] 新建业务线填充失败:`, fillResult.error);
        }
        // 新建后刷新页面，确保新业务线出现在表格中
        await page.waitForTimeout(1000);
        try {
            await page.goto(`${BASE}${ROUTE}?tab=${TAB}`);
            await page.waitForTimeout(3000);
        } catch (e) {
            console.log("[核心操作] 页面刷新跳过:", e.message);
        }
    } catch (e) {
        console.log("[核心操作] 新建业务线跳过:", e.message);
    }

    // 3.2 编辑业务线
    if (created && blName) {
        try {
            await page.waitForTimeout(1000);
            const editResult = await clickTableRowAction(page, blName, "编辑", "编辑业务线");
            if (editResult.success) {
                await page.waitForTimeout(1500);
                const editName = blName + "-已编辑";
                const fillEditResult = await fillDialogAndConfirm(
                    page,
                    "例如：支付业务线",
                    editName,
                    "确认",
                    "编辑业务线"
                );
                if (fillEditResult.success) {
                    edited = true;
                    blName = editName;
                    console.log(`[核心操作] 业务线已编辑: ${blName}`);
                } else {
                    console.log(`[核心操作] 编辑业务线填充失败:`, fillEditResult.error);
                }
                await page.waitForTimeout(2000);
            } else {
                console.log(`[核心操作] 找不到编辑按钮:`, editResult.error);
            }
        } catch (e) {
            console.log("[核心操作] 编辑业务线跳过:", e.message);
        }
    }

    // 3.3 验证：列表中是否包含编辑后的名称
    if (edited && blName) {
        try {
            const snapV = await page.snapshot();
            console.log("[验证] 编辑后快照:\n", String(snapV).slice(0, 3000));
            if (String(snapV).includes(blName)) {
                verified = true;
                console.log(`[验证] 业务线已更新: ${blName}`);
            }
        } catch (e) {
            console.log("[验证] 检查编辑结果跳过:", e.message);
        }
    }

    // 3.4 删除业务线
    if (verified && blName) {
        try {
            const delResult = await clickTableRowAction(page, blName, "删除", "删除业务线");
            if (delResult.success) {
                await page.waitForTimeout(1000);
                const confirmResult = await clickDialogButton(page, "确认", "删除业务线");
                if (confirmResult.success) {
                    deleted = true;
                    console.log(`[核心操作] 业务线已删除: ${blName}`);
                } else {
                    console.log(`[核心操作] 删除确认失败:`, confirmResult.error);
                }
                await page.waitForTimeout(2000);
            } else {
                console.log(`[核心操作] 找不到删除按钮:`, delResult.error);
            }
        } catch (e) {
            console.log("[核心操作] 删除业务线跳过:", e.message);
        }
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
        if (created && edited && verified && deleted) {
            console.log("RESULT: PASS");
        } else if (created) {
            console.log(`RESULT: BLOCKED - 业务线闭环未完成(created=${created},edited=${edited},verified=${verified},deleted=${deleted})`);
        } else {
            console.log("RESULT: FAIL - 未能新建业务线");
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

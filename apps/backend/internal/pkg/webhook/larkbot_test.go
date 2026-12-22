package webhook

import (
	"strings"
	"testing"
)

// 下面三段是 2026-09-15 对 Lark 真实接口抓到的原样响应，不是编的样例。
const (
	larkRealSuccess     = `{"StatusCode":0,"StatusMessage":"success","code":0,"data":{},"msg":"success"}`
	larkRealWrongFormat = `{"code":19002,"data":{},"msg":"params error, msg_type need"}`
	larkRealBadToken    = `{"code":19001,"data":{},"msg":"param invalid: incoming webhook access token invalid"}`
)

// 这一条是整个 C′ 的立身之本：Lark 失败也回 HTTP 200。
// 只要有人把判据改回"只看状态码"，这个测试就会红。
func TestLarkRejectionMustNotCountAsDelivered(t *testing.T) {
	for name, body := range map[string]string{
		"报文格式不对":  larkRealWrongFormat,
		"机器人地址失效": larkRealBadToken,
	} {
		t.Run(name, func(t *testing.T) {
			got := JudgeBody(PresetLarkBot, []byte(body))
			if got.Accepted {
				t.Fatal("Lark 明确拒收了，却被判成送达——这正是那 21 条假「已送达」的成因")
			}
			if !got.Confirmed {
				t.Fatal("这种情况我们是**能**确认的，不该标成判不出")
			}
			if got.Retryable {
				t.Fatal("配置类错误重试一百次也是同一个结果，只会把连续失败计数刷满")
			}
			if !strings.Contains(got.Reason, "Lark 没收下") {
				t.Fatalf("原因要让人一眼看懂：%q", got.Reason)
			}
		})
	}
}

func TestLarkSuccessIsConfirmedDelivered(t *testing.T) {
	got := JudgeBody(PresetLarkBot, []byte(larkRealSuccess))
	if !got.Accepted || !got.Confirmed {
		t.Fatalf("Lark 说 code=0 success，应判为确认送达，got %+v", got)
	}
	if got.Reason != "" {
		t.Fatalf("成功的投递不该有失败原因：%q", got.Reason)
	}
}

func TestLarkRateLimitIsRetryableButOthersAreNot(t *testing.T) {
	if got := JudgeBody(PresetLarkBot, []byte(`{"code":11232,"msg":"too many request"}`)); !got.Retryable {
		t.Fatal("限流是暂时的，必须可重试")
	}
	if got := JudgeBody(PresetLarkBot, []byte(`{"code":19024,"msg":"key words not found"}`)); got.Retryable {
		t.Fatal("关键词没命中是配置问题，重试无意义")
	}
}

// 判不出来就不判：用户可能把 Lark 格式配给了一个并非 Lark 的地址。
// 凭猜停掉别人的订阅，就是生产上出过的那类"拦了不该拦的人"。
func TestUnparseableBodyIsNotJudged(t *testing.T) {
	for _, body := range []string{``, `<html>ok</html>`, `{"hello":"world"}`, `null`} {
		got := JudgeBody(PresetLarkBot, []byte(body))
		if !got.Accepted {
			t.Fatalf("判不出来却把订阅判失败了，body=%q", body)
		}
		if got.Confirmed {
			t.Fatalf("判不出来就不能说自己确认了，body=%q", body)
		}
	}
}

// 原始 JSON 格式：我们不猜别人服务的响应体语义（对标 GitLab），
// 但也绝不谎称"已确认送达"。
func TestCustomPresetNeverClaimsConfirmation(t *testing.T) {
	got := JudgeBody("custom", []byte(`{"code":19002,"msg":"whatever"}`))
	if !got.Accepted {
		t.Fatal("对标 GitLab：2xx 即视为成功，不替用户猜他自己服务的语义")
	}
	if got.Confirmed {
		t.Fatal("没有判据就不能说「已送达」，页面必须如实说「对方已应答」")
	}
}

func TestIsLarkBotURL(t *testing.T) {
	yes := []string{
		"https://open.larksuite.com/open-apis/bot/v2/hook/6dea50e3-9b46-41a1-bae1-253a40c09021",
		"https://open.feishu.cn/open-apis/bot/v2/hook/abc",
		"HTTPS://OPEN.LARKSUITE.COM/open-apis/bot/v2/hook/abc",
	}
	no := []string{
		"https://open.larksuite.com/open-apis/im/v1/messages", // 不是群机器人
		"https://example.com/open-apis/bot/v2/hook/abc",       // 域名不对，可能是钓鱼
		"https://my-service.internal/codrive-hook",
		"not a url at all",
		"",
	}
	for _, u := range yes {
		if !IsLarkBotURL(u) {
			t.Fatalf("应认出是 Lark 群机器人：%s", u)
		}
	}
	for _, u := range no {
		if IsLarkBotURL(u) {
			t.Fatalf("不该认成 Lark 群机器人：%s", u)
		}
	}
}

// 变换必须基于**真实 payload 字段**。这里用的是 nexus_outbox 里真实出现过的形状：
// 工作项用 title、需求用 name、评论只有 content，且都没有编号字段。
func TestTransformLarkBotUsesRealPayloadShapes(t *testing.T) {
	// 生产上翻译由 logic 注入平台枚举；这里注入一个最小的，测的是"变换会用它"。
	SetStatusLabeler(func(objectType, value string) string {
		if objectType == "work_item" && value == "in_progress" {
			return "进行中"
		}
		return ""
	})
	defer SetStatusLabeler(nil)
	base := "https://gate-codriver-test.gatexsecurity.com"
	env := CodriveEnvelope{
		EventType: "work_item.status_changed",
		Actor:     map[string]any{"name": "dorothy-qc"},
		Scope:     map[string]any{"spaceId": "sp 1", "requirementId": "rq-1"},
		Object:    map[string]any{"type": "work_item", "id": "wi-1"},
		Payload:   map[string]any{"title": "M4-4.3-V-A-后天绿", "status": "in_progress"},
	}
	msg, err := TransformLarkBot(env, base)
	if err != nil {
		t.Fatal(err)
	}
	text, linkText, href := larkPostPlain(t, msg)
	for _, want := range []string{"M4-4.3-V-A-后天绿", "进行中", "dorothy-qc"} {
		if !strings.Contains(text, want) {
			t.Fatalf("消息里缺 %q：\n%s", want, text)
		}
	}
	// 地址进 href，不摊在正文里；文字要认得出点进去是哪个对象。
	if href != base+"/project-space/requirements/rq-1?spaceId=sp+1" {
		t.Fatalf("链接地址不对：%q", href)
	}
	if linkText != "M4-4.3-V-A-后天绿" {
		t.Fatalf("可点文字不对：%q", linkText)
	}
	if strings.Contains(text, "https://") {
		t.Fatalf("地址不该原样摊进正文：\n%s", text)
	}
}

// payload 是 nexus_outbox 原样透传，字段有无完全不保证。
// 缺字段时整行不出现，绝不能输出"状态：<nil>"这种东西，更不能发空消息。
func TestTransformLarkBotToleratesMissingFields(t *testing.T) {
	msg, err := TransformLarkBot(CodriveEnvelope{EventType: "requirement.created"}, "")
	if err != nil {
		t.Fatal(err)
	}
	text, _, _ := larkPostPlain(t, msg)
	if strings.TrimSpace(text) == "" {
		t.Fatal("空消息会被 Lark 拒掉")
	}
	for _, bad := range []string{"<nil>", "状态：\n", "操作人：\n", "map["} {
		if strings.Contains(text, bad) {
			t.Fatalf("漏出了内部表示 %q：\n%s", bad, text)
		}
	}
}

// 认不出的状态原样透出——显示一个英文状态，好过编一个中文的骗人。
// 翻译由 logic 注入（平台枚举真源）；这里没注入，就该原样。
func TestUnknownStatusPassesThroughUntranslated(t *testing.T) {
	SetStatusLabeler(nil)
	if got := larkStatusText("bug", "some_brand_new_status"); got != "some_brand_new_status" {
		t.Fatalf("未知状态被改写了：%q", got)
	}
	SetStatusLabeler(func(objectType, value string) string {
		if objectType == "bug" && value == "reopened" {
			return "重新打开"
		}
		return ""
	})
	defer SetStatusLabeler(nil)
	if got := larkStatusText("bug", "reopened"); got != "重新打开" {
		t.Fatalf("注入的翻译没生效：%q", got)
	}
	if got := larkStatusText("bug", "suspended"); got != "suspended" {
		t.Fatalf("翻不出来的也要原样透出，不能空：%q", got)
	}
}

// 看到"状态变了"却不知道从哪变来，等于没说。信封里带 changes.status 时必须写成"从 → 到"。
func TestLarkStatusLineShowsFromAndTo(t *testing.T) {
	SetStatusLabeler(nil)
	env := CodriveEnvelope{
		EventType: "bug.status_changed",
		Object:    map[string]any{"type": "bug", "id": "b1", "no": "BUG-1198", "title": "超长", "status": "suspended", "status_label": "已挂起"},
		Payload:   map[string]any{"status": "suspended"},
		Changes:   map[string]any{"status": map[string]any{"from": "reopened", "to": "suspended", "from_label": "重新打开", "to_label": "已挂起"}},
	}
	msg, _ := TransformLarkBot(env, "")
	text, _, _ := larkPostPlain(t, msg)
	if !strings.Contains(text, "状态：重新打开 → 已挂起") {
		t.Fatalf("没写成从→到：\n%s", text)
	}
	if !strings.Contains(text, "【Bug 状态变更】BUG-1198 超长") {
		t.Fatalf("规范化的编号+标题没用上：\n%s", text)
	}
	// 没有 changes 时退回当前状态的中文（object.status_label）
	env.Changes = nil
	msg, _ = TransformLarkBot(env, "")
	text, _, _ = larkPostPlain(t, msg)
	if !strings.Contains(text, "状态：已挂起") || strings.Contains(text, "→") {
		t.Fatalf("无 changes 时应只写当前状态中文：\n%s", text)
	}
}

// webBaseURL 没配时不能贴一个相对路径进群——没人点得开。
func TestNoLinkWhenWebBaseURLMissing(t *testing.T) {
	msg, _ := TransformLarkBot(CodriveEnvelope{
		EventType: "requirement.updated",
		Scope:     map[string]any{"requirementId": "rq-1"},
		Payload:   map[string]any{"name": "某需求"},
	}, "  ")
	text, linkText, href := larkPostPlain(t, msg)
	if strings.Contains(text, "/project-space/") || href != "" || linkText != "" {
		t.Fatalf("贴了个点不开的相对路径：text=%q linkText=%q href=%q", text, linkText, href)
	}
}

// larkPostPlain 把 post 报文摊平成纯文本，方便老断言继续按"消息里有没有这句话"来验。
// 顺便把可点文字与地址分开返回——链接要的就是"文字可点、地址不摊开"。
func larkPostPlain(t *testing.T, msg map[string]any) (text string, linkText string, href string) {
	t.Helper()
	if msg["msg_type"] != "post" {
		t.Fatalf("Lark 要求 msg_type，缺了就是 19002：%+v", msg)
	}
	content, _ := msg["content"].(map[string]any)
	post, _ := content["post"].(map[string]any)
	zh, _ := post["zh_cn"].(map[string]any)
	title, _ := zh["title"].(string)
	lines := []string{title}
	paragraphs, _ := zh["content"].([]any)
	for _, p := range paragraphs {
		items, _ := p.([]any)
		var parts []string
		for _, it := range items {
			el, _ := it.(map[string]any)
			txt, _ := el["text"].(string)
			parts = append(parts, txt)
			if el["tag"] == "a" {
				linkText, _ = el["text"].(string)
				href, _ = el["href"].(string)
			}
		}
		lines = append(lines, strings.Join(parts, ""))
	}
	return strings.Join(lines, "\n"), linkText, href
}

// 独立 Bug 的事件里没有 scope.requirementId——2026-09-19 在 @abee-test 群里建 BUG-2897
// 实测就是这个形状，旧逻辑推不出地址，那条可点文字整个不出现。
// 扇出已经按对象类型算好 object.url，这里必须用它，Bug 要点进 Bug 页而不是别处。
func TestLinkUsesEnrichedObjectURLForStandaloneBug(t *testing.T) {
	base := "https://gate-codriver-test.gatexsecurity.com"
	msg, err := TransformLarkBot(CodriveEnvelope{
		EventType: "bug.created",
		Scope:     map[string]any{"spaceId": "sp-1"},
		Object: map[string]any{
			"type":  "bug",
			"id":    "d16369aa",
			"no":    "BUG-2897",
			"title": "Lark webhook 富文本链接验证",
			"url":   base + "/project-space/bugs/d16369aa?spaceId=sp-1",
		},
		Payload: map[string]any{"title": "Lark webhook 富文本链接验证"},
	}, base)
	if err != nil {
		t.Fatal(err)
	}
	text, linkText, href := larkPostPlain(t, msg)
	if href != base+"/project-space/bugs/d16369aa?spaceId=sp-1" {
		t.Fatalf("Bug 应该点进 Bug 详情页，拿到的是 %q", href)
	}
	if linkText != "BUG-2897 Lark webhook 富文本链接验证" {
		t.Fatalf("可点文字要认得出是哪条 Bug：%q", linkText)
	}
	if strings.Contains(text, base) && linkText == "" {
		t.Fatalf("地址摊在正文里了：\n%s", text)
	}
}

// object.url 跟着信封从 nexus_outbox 透传过来，不能让任意一条 payload 把外站地址
// 塞进群消息里当可点链接。对不上本站就当它不存在，退回按 requirementId 推。
func TestLinkRejectsForeignObjectURL(t *testing.T) {
	base := "https://gate-codriver-test.gatexsecurity.com"
	msg, err := TransformLarkBot(CodriveEnvelope{
		EventType: "work_item.updated",
		Scope:     map[string]any{"spaceId": "sp-1", "requirementId": "rq-9"},
		Object: map[string]any{
			"type": "work_item",
			"id":   "wi-9",
			"url":  "https://evil.example.com/project-space/bugs/x",
		},
		Payload: map[string]any{"title": "某工作项"},
	}, base)
	if err != nil {
		t.Fatal(err)
	}
	_, _, href := larkPostPlain(t, msg)
	if href != base+"/project-space/requirements/rq-9?spaceId=sp-1" {
		t.Fatalf("外站地址不该被采信，应退回需求页，拿到的是 %q", href)
	}
}

// 前缀比较不能只看 strings.HasPrefix(base)——同一串打头的别的站点会蒙混过关。
func TestLinkRejectsLookalikeHost(t *testing.T) {
	base := "https://gate-codriver-test.gatexsecurity.com"
	msg, err := TransformLarkBot(CodriveEnvelope{
		EventType: "bug.created",
		Object: map[string]any{
			"type": "bug",
			"id":   "b-1",
			"url":  base + ".evil.example.com/project-space/bugs/b-1",
		},
		Payload: map[string]any{"title": "某 Bug"},
	}, base)
	if err != nil {
		t.Fatal(err)
	}
	_, _, href := larkPostPlain(t, msg)
	if href != "" {
		t.Fatalf("仿冒域名被当成本站了：%q", href)
	}
}

// 「打开」是动词提示，不该跟着变蓝——2026-09-19 Jory 在群里指出这一点。
// 蓝色只标"点进去是哪个对象"；动词染蓝会让人以为它是对象名的一部分。
func TestLinkPrefixIsPlainTextNotPartOfTheAnchor(t *testing.T) {
	base := "https://gate-codriver-test.gatexsecurity.com"
	msg, err := TransformLarkBot(CodriveEnvelope{
		EventType: "bug.created",
		Object: map[string]any{
			"type": "bug", "id": "b-1", "no": "BUG-2898",
			"title": "Lark 链接可点文字复验",
			"url":   base + "/project-space/bugs/b-1",
		},
		Payload: map[string]any{"title": "Lark 链接可点文字复验"},
	}, base)
	if err != nil {
		t.Fatal(err)
	}
	text, linkText, href := larkPostPlain(t, msg)
	if strings.Contains(linkText, "打开") {
		t.Fatalf("「打开」被算进链接里了：%q", linkText)
	}
	if linkText != "BUG-2898 Lark 链接可点文字复验" {
		t.Fatalf("蓝色那段应该正好是对象本身：%q", linkText)
	}
	if !strings.Contains(text, "打开 BUG-2898 Lark 链接可点文字复验") {
		t.Fatalf("整行读起来要还是「打开 <对象>」：\n%s", text)
	}
	if href == "" {
		t.Fatal("链接地址丢了")
	}
}

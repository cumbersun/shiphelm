package logic

import (
	"strings"
	"testing"

	webhookpkg "gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

// 重发的两条判据同时是**服务端门禁**和**页面按钮的依据**。
// 一旦有人只改其中一处（比如放开 retry_wait 却忘了 ReplayDelivery 里的检查），
// 页面就会出现"点了必然报错"的按钮——这正是 2026-09-15 端到端自测撞到的那个坑。
//
// 放在 logic 包而不是 repo 包：internal/repo 的测试目前编译不过
// （task_repo_test.go 引用了已被删除的 resolveTaskCompletionArtifactIDs，
// 干净的 master 上同样如此，与本次无关），放那儿等于写了个跑不起来的测试。
func TestReplayGuardMatchesWhatTheButtonPromises(t *testing.T) {
	if !repo.IsTestDeliveryEventID("test_1435e94c-0000") {
		t.Fatal("测试件没被认出来，页面会给它一个点了必然 400 的重发按钮")
	}
	if !repo.IsTestDeliveryEventID("  test_abc  ") {
		t.Fatal("带空白的 event_id 也要认出来，存进库的值不保证干净")
	}
	if repo.IsTestDeliveryEventID("5a0b48af-521a-4a2e-9a0d-000000000000") {
		t.Fatal("真事件被误判成测试件，会让人重发不了本该能重发的记录")
	}
	if repo.IsTestDeliveryEventID("") {
		t.Fatal("空 event_id 不该算测试件")
	}

	replayable := map[string]bool{
		repo.WebhookDeliverySucceeded:   true,
		repo.WebhookDeliveryFailedFinal: true,
		repo.WebhookDeliveryPending:     false,
		repo.WebhookDeliverySending:     false,
		repo.WebhookDeliveryRetryWait:   false,
		"":                              false,
		"whatever":                      false,
	}
	for status, want := range replayable {
		if got := repo.ReplayableDeliveryStatus(status); got != want {
			t.Fatalf("状态 %q 的重发口径变了：want %v，got %v", status, want, got)
		}
	}
}

// 「发一条测试」和投递记录列表必须用同一份翻译。
// 测试返回内部 DTO 时页面拿不到人话字段，只能含糊地说一句"没送到"——
// 而测试这个动作的全部意义就是立刻说清楚为什么没送到。
func TestTestSendAndListShareTheSameHumanReadableMapping(t *testing.T) {
	raw := types.WebhookDeliveryDTO{
		ID:             "d1",
		EventID:        "test_abc",
		EventType:      "requirement.updated",
		Status:         repo.WebhookDeliveryFailedFinal,
		ResponseStatus: 404,
		ErrorMessage:   "not found",
		AttemptCount:   1,
	}
	got := (&WebhookLogic{}).mapUserDelivery(raw, repo.WebhookPresetCustom, nil)
	if got.StatusText == "" || got.StatusText == got.Status {
		t.Fatalf("结果没翻成人话：%q", got.StatusText)
	}
	if got.DeliveryConfirmed {
		t.Fatal("原始 JSON 格式没有判据，不能声称已确认送达")
	}
	if !strings.Contains(got.ReasonText, "地址不存在") {
		t.Fatalf("原因没翻成人话：%q", got.ReasonText)
	}
	if got.EventLabel == "" || got.EventLabel == got.EventType {
		t.Fatalf("事件没翻成人话：%q", got.EventLabel)
	}
	if !got.IsTest {
		t.Fatal("测试件没被标出来，页面会给它一个点了必然报错的重发按钮")
	}
	if got.Replayable {
		t.Fatal("测试件不该被标成可重发")
	}
}

// 成功那一档的文案必须跟着"我们到底能不能确认"走。
// 把 2xx 一律说成「已送达」，正是那 21 条其实一条都没进群的假成功的由来。
func TestSucceededTextTellsConfirmedFromMerelyAnswered(t *testing.T) {
	raw := types.WebhookDeliveryDTO{
		ID: "d1", EventID: "real-1", EventType: "requirement.updated",
		Status: repo.WebhookDeliverySucceeded, ResponseStatus: 200,
		ResponseBodyExcerpt: `{"code":0,"msg":"success"}`,
	}

	lark := (&WebhookLogic{}).mapUserDelivery(raw, repo.WebhookPresetLarkBot, nil)
	if !lark.DeliveryConfirmed || lark.StatusText != "已送达" {
		t.Fatalf("有判据的格式确认送达后应说「已送达」，got %q / confirmed=%v", lark.StatusText, lark.DeliveryConfirmed)
	}

	custom := (&WebhookLogic{}).mapUserDelivery(raw, repo.WebhookPresetCustom, nil)
	if custom.DeliveryConfirmed {
		t.Fatal("没有判据却声称确认了")
	}
	if custom.StatusText == "已送达" {
		t.Fatalf("只知道对方回了 2xx，不能说「已送达」：%q", custom.StatusText)
	}
	if custom.ResponseExcerpt == "" {
		t.Fatal("对方回的话要透出来，否则「回了 2xx 但没收下」在页面上不可见")
	}
}

// 两个包互不依赖，preset 常量只能靠测试保证不漂。
func TestPresetConstantsStayInSync(t *testing.T) {
	if repo.WebhookPresetLarkBot != webhookpkg.PresetLarkBot {
		t.Fatalf("preset 常量漂了：repo=%q pkg=%q", repo.WebhookPresetLarkBot, webhookpkg.PresetLarkBot)
	}
}

// 加了新 preset 却忘了放进校验白名单，是 2026-09-15 真踩到的坑：
// 单测全绿（它们不走 validateWebhookRecord），一到真实环境保存就 400
// 「unsupported preset: lark-bot」。这条守卫让下次漏掉时在单测阶段就红。
func TestEveryDefinedPresetPassesValidation(t *testing.T) {
	for _, preset := range []string{
		repo.WebhookPresetCustom,
		repo.WebhookPresetNexusPlatform,
		repo.WebhookPresetLarkBot,
	} {
		if !isSupportedWebhookPreset(preset) {
			t.Fatalf("preset %q 已定义却过不了校验——保存时会 400", preset)
		}
	}
	if isSupportedWebhookPreset("something-new") {
		t.Fatal("白名单不该放行没定义过的 preset")
	}
}

// 输出格式与 preset 的双向映射必须自洽，否则页面选了 lark、存进去却是 custom。
func TestFormatAndPresetRoundTrip(t *testing.T) {
	for format, wantPreset := range map[string]string{
		"lark": repo.WebhookPresetLarkBot,
		"raw":  repo.WebhookPresetCustom,
	} {
		preset, ok := presetForUserFormat(format)
		if !ok || preset != wantPreset {
			t.Fatalf("format %q → preset %q（ok=%v），want %q", format, preset, ok, wantPreset)
		}
		if back := userWebhookFormatOf(preset); back != format {
			t.Fatalf("preset %q 反向映射成了 %q，want %q", preset, back, format)
		}
	}
	if _, ok := presetForUserFormat("markdown"); ok {
		t.Fatal("没定义过的格式不该被接受")
	}
}

// 地址自动识别要真的落到 preset 上。
func TestPresetForURLDetectsLarkBot(t *testing.T) {
	lark := "https://open.larksuite.com/open-apis/bot/v2/hook/6dea50e3-9b46-41a1-bae1-253a40c09021"
	if got := presetForURL(lark); got != repo.WebhookPresetLarkBot {
		t.Fatalf("Lark 群机器人地址没被认出来：%q", got)
	}
	if got := presetForURL("https://my-service.internal/hook"); got != repo.WebhookPresetCustom {
		t.Fatalf("普通地址被认成了 %q", got)
	}
}

// preset 有两道闸：一道管"系统里存在哪些"，一道管"个人订阅能选哪几种"。
// 2026-09-15 加 lark-bot 时两道都漏了，真实环境连撞两次 400。
// 这条守卫把两道闸和「输出格式」的定义绑在一起：以后加格式，漏哪道都会红。
func TestUserWebhookAcceptsExactlyTheDefinedFormats(t *testing.T) {
	for _, format := range []string{"raw", "lark"} {
		preset, ok := presetForUserFormat(format)
		if !ok {
			t.Fatalf("格式 %q 映射不到 preset", format)
		}
		if !isSupportedWebhookPreset(preset) {
			t.Fatalf("格式 %q 对应的 preset %q 过不了系统白名单", format, preset)
		}
		if !isUserWebhookPreset(preset) {
			t.Fatalf("格式 %q 对应的 preset %q 过不了个人订阅这道闸——保存必 400", format, preset)
		}
	}
	// nexus-platform 是平台自己发给 Nexus 的，个人订阅不该能选。
	if isUserWebhookPreset(repo.WebhookPresetNexusPlatform) {
		t.Fatal("个人订阅不该允许系统预置 preset")
	}
}

// 确认是一个关于**过去**的断言，而输出格式是可以随时改的。
// 把订阅从原始 JSON 改成 Lark 消息之后，此前那些没判过的历史投递
// 不能追溯地变成「已送达」——那正是这次要根除的那种谎。
func TestConfirmationRequiresEvidenceNotJustCurrentFormat(t *testing.T) {
	historical := types.WebhookDeliveryDTO{
		ID: "old-1", EventID: "real-old", EventType: "requirement.updated",
		Status: repo.WebhookDeliverySucceeded, ResponseStatus: 200,
		ResponseBodyExcerpt: "", // 那时候还没开始存对方的回话
	}
	got := (&WebhookLogic{}).mapUserDelivery(historical, repo.WebhookPresetLarkBot, nil)
	if got.DeliveryConfirmed {
		t.Fatal("没留下对方那句话，却因为订阅现在是 Lark 格式就追溯说「已送达」")
	}
	if got.StatusText == "已送达" {
		t.Fatalf("历史记录的说法被改写了：%q", got.StatusText)
	}

	withEvidence := historical
	withEvidence.ResponseBodyExcerpt = `{"code":0,"msg":"success"}`
	if !(&WebhookLogic{}).mapUserDelivery(withEvidence, repo.WebhookPresetLarkBot, nil).DeliveryConfirmed {
		t.Fatal("有证据时应当确认送达")
	}
}

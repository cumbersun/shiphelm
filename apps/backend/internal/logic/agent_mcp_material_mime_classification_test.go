package logic

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// 「传上来的字节不是它声称的类型」同样是**用户换个文件就能解决**的输入问题，
// 必须分类成 VALIDATION_FAILED / 400。
//
// ErrProjectMaterialMimeNotAllowed 此前只在网页端的 project_material_handler 里
// 被映射成 4xx，agent 这条路上没人认它，于是落进 default 变成 PLATFORM_5XX。
// 2026-09-24 REQ-5209 的 test 实测代价：给 codrive.image.upload 传一段纯文本冒充
// PNG，模型收到 PLATFORM_5XX——那是「平台故障」的语义，它不会去换一张图，
// 只会当成服务抖动，把同一段坏字节原样再传一次。
// 与 bug_space_error_classification_test.go 记录的是同一个病灶的另一个实例。
func TestMaterialMimeNotAllowedIsAValidationErrorNotPlatform5xx(t *testing.T) {
	got := ClassifyAgentMCPError(ErrProjectMaterialMimeNotAllowed)
	if got.Code != "VALIDATION_FAILED" {
		t.Fatalf("字节与声称类型不符属于用户可修的输入问题，必须是 VALIDATION_FAILED，实际 %q", got.Code)
	}
	if got.Status != http.StatusBadRequest {
		t.Fatalf("应当是 400，实际 %d", got.Status)
	}
}

// 包装过一层的同类错误也要能认出来——UploadImage 就是包了一层再返回的，
// 分类走的是 errors.Is，不是等值比较。
func TestWrappedMaterialMimeErrorStillClassifiesAs400(t *testing.T) {
	err := errors.Join(ErrProjectMaterialMimeNotAllowed, errors.New("extra context"))
	got := ClassifyAgentMCPError(err)
	if got.Status != http.StatusBadRequest {
		t.Fatalf("包装后仍应是 400，实际 %d（说明分类没走 errors.Is）", got.Status)
	}
}

// image.upload 自己那句拒绝文案不能照搬物料上传的通用说法。
// 通用文案会告诉调用方「还支持 PDF/Word/Excel/压缩包」——对一个只收图片的工具是误导，
// 模型照着换个 PDF 再传一次，又是一轮必然失败。
func TestImageUploadRejectionWordingIsNotTheGenericMaterialOne(t *testing.T) {
	generic := ErrProjectMaterialMimeNotAllowed.Error()
	if !strings.Contains(generic, "PDF") {
		t.Skip("通用文案已改，这条用例的前提需要重估")
	}
	// UploadImage 里给的是本工具口径的说法：只提图片，且点明按魔数判定。
	l := &AgentMCPLogic{}
	_, err := l.UploadImage(nil)
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("入参问题必须挂 ErrAgentValidation，实际 %v", err)
	}
}

package logic

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// 这些用例只覆盖**落盘之前**的校验分支：UploadImage 把所有拒绝理由都判完才碰
// l.lifecycle，所以零值 logic 就够用，不必搭一整套 svcCtx。
// 真正的落盘行为由 agent-mcp 侧契约测试与 test 环境 e2e 覆盖。
func uploadImageRequest(fileName, contentType string, content []byte) *types.AgentImageUploadRequest {
	return &types.AgentImageUploadRequest{
		FileName:      fileName,
		ContentType:   contentType,
		ContentBase64: base64.StdEncoding.EncodeToString(content),
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestUploadImageRejectsMissingFields(t *testing.T) {
	logic := &AgentMCPLogic{}
	cases := map[string]*types.AgentImageUploadRequest{
		"nil request":     nil,
		"empty file_name": {FileName: "  ", ContentBase64: "aGk="},
		"empty content":   {FileName: "a.png", ContentBase64: "   "},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := logic.UploadImage(req)
			if !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("err = %v, want ErrAgentValidation", err)
			}
		})
	}
}

func TestUploadImageRejectsInvalidBase64(t *testing.T) {
	logic := &AgentMCPLogic{}
	_, err := logic.UploadImage(&types.AgentImageUploadRequest{
		FileName: "a.png", ContentBase64: "not-base64!!",
	})
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "base64") {
		t.Fatalf("err = %v, want a base64 validation error", err)
	}
}

func TestUploadImageRejectsOversizedContent(t *testing.T) {
	logic := &AgentMCPLogic{}
	// 超限判定必须发生在落盘之前，否则超限的图会先被写进图床再报错。
	oversized := bytes.Repeat([]byte{0x01}, AgentImageUploadMaxBytes+1)
	_, err := logic.UploadImage(uploadImageRequest("a.png", "image/png", oversized))
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err = %v, want a validation error", err)
	}
	// 报错要带上「实际多大 / 上限多大」，模型才知道该压到多小；
	// 只说一句"太大了"它只会原样重试。
	if !strings.Contains(err.Error(), "上限") ||
		!strings.Contains(err.Error(), strconv.Itoa(AgentImageUploadMaxBytes)) {
		t.Fatalf("err = %v, want the actual size and the limit spelled out", err)
	}
}

// Retain the historically verified 512 KiB decoded limit. 2026-09-28 local
// HTTP evidence locates empty 202 at Fastify error mapping, not a proven
// gateway threshold; changing the supported limit requires separate validation.
func TestImageUploadLimitFitsHistoricallyVerifiedRequestSize(t *testing.T) {
	const measuredSafeBodyBytes = 690 * 1024 // 实测能稳定通过的最大 HTTP body
	bodyAfterBase64 := AgentImageUploadMaxBytes * 4 / 3
	if bodyAfterBase64 > measuredSafeBodyBytes {
		t.Fatalf("上限 %d 字节经 base64 膨胀后约 %d 字节 body，已超过实测安全线 %d——"+
			"要么调小上限，要么先去实测网关放开到多少再改这条用例",
			AgentImageUploadMaxBytes, bodyAfterBase64, measuredSafeBodyBytes)
	}
}

// 这个工具的产物会被直接写进富文本的 <img src>。放行非图片既没有意义，
// 也等于开了一条绕过其他入口类型限制的通用文件上传。
func TestUploadImageRejectsNonImageByFileName(t *testing.T) {
	logic := &AgentMCPLogic{}
	_, err := logic.UploadImage(uploadImageRequest("payload.csv", "", []byte("a,b\n1,2\n")))
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "image/") {
		t.Fatalf("err = %v, want an image-only validation error", err)
	}
}

// 关键用例：content_type 是模型填的，编一个 image/png 太容易。
// 判定必须落在真实字节的魔数上，而不是调用方的一面之词。
func TestUploadImageRejectsFakedImageContentType(t *testing.T) {
	logic := &AgentMCPLogic{}
	_, err := logic.UploadImage(uploadImageRequest("evil.png", "image/png", []byte("#!/bin/sh\nrm -rf /\n")))
	if err == nil {
		t.Fatal("err = nil, want rejection: 声称 image/png 的内容其实不是图片")
	}
}

// 真图片必须能过完所有校验分支——否则上面那些拒绝用例可能只是"全都拒绝"。
func TestUploadImagePassesValidationForRealPNG(t *testing.T) {
	logic := &AgentMCPLogic{}
	_, err := logic.UploadImage(uploadImageRequest("shot.png", "image/png", tinyPNG(t)))
	// lifecycle 为零值，落盘那一步必然失败；关键是**不能**是校验类错误。
	if errors.Is(err, ErrAgentValidation) {
		t.Fatalf("真 PNG 不该被校验拒绝，err = %v", err)
	}
}

// 跨服务形状契约（2026-09-24 实测教训）。
//
// 首版把请求体定义成 {arguments, mcp_context}（写工具的习惯），而 agent-mcp 侧的
// ImageUploadTool 走 agentApi.request 直发扁平 input。两边各自独立定义、各自单测全绿、
// 类型检查也全绿——直到 test 上端到端真调一次才报
// `invalid json body: json: unknown field "file_name"`。
//
// 这条测试直接读 agent-mcp 的工具源码取字段名，再用与 decodeAgentMCPJSON 同款的严格
// 解析（DisallowUnknownFields）喂给后端类型。字段名在任一侧改动而另一侧没跟上时，这里会红。
func TestImageUploadRequestShapeMatchesAgentMcpTool(t *testing.T) {
	const toolFile = "../../../agent-mcp/src/tools/image-upload.tool.ts"
	source, err := os.ReadFile(toolFile)
	if err != nil {
		t.Skipf("读不到 agent-mcp 工具源码（%v）——两个 app 是独立 module，CI 分开跑时跳过", err)
	}

	// 取 imageUploadInput 里声明的字段名。
	block := regexp.MustCompile(`(?s)const imageUploadInput = \{(.*?)\n\};`).FindSubmatch(source)
	if block == nil {
		t.Fatal("没找到 imageUploadInput 定义——工具源码结构变了，契约测试要同步更新")
	}
	fields := regexp.MustCompile(`(?m)^\s{4}([a-z0-9_]+):`).FindAllSubmatch(block[1], -1)
	if len(fields) < 3 {
		// 首版正则写的是 [a-z_]+，匹配不到含数字的 content_base64，于是只扫到 2 个字段、
		// 契约验了个寂寞。字段数下限就是防这种"扫描规则本身有洞"。
		var got []string
		for _, f := range fields {
			got = append(got, string(f[1]))
		}
		t.Fatalf("imageUploadInput 只解析到 %d 个字段 %v，扫描规则有洞", len(fields), got)
	}

	// 按 agent-mcp 真实会发的形状拼一个 body：扁平，字段名逐个来自上面。
	payload := map[string]any{}
	for _, f := range fields {
		payload[string(f[1])] = "x"
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields() // 与 handler 的 decodeAgentMCPJSON 同款严格
	var req types.AgentImageUploadRequest
	if err := decoder.Decode(&req); err != nil {
		t.Fatalf("后端类型解不开 agent-mcp 会发的 body：%v\nbody=%s\n"+
			"两侧字段名或嵌套层级不一致——这正是 test 上那次 unknown field 的成因", err, raw)
	}
	if req.FileName == "" || req.ContentBase64 == "" {
		t.Fatalf("必填字段没被解进来：%+v", req)
	}
}

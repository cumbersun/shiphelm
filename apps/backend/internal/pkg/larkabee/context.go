package larkabee

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// MentionedUser 是消息里被 @ 到的一个人（机器人自身不在此列）。
// Key 是 Lark 正文里的占位符（如 "@_user_2"），UserID 是反查到的 Codrive 用户 id（查不到为空）。
type MentionedUser struct {
	Key    string
	Name   string
	OpenID string
	UserID string
	// UserKey 是 Codrive 的 user_key（登录名）。网页悬浮窗的 <mentions> 契约带这个字段，
	// Abee 的系统提示也按它来读，Lark 侧必须给齐，不能只给 id。
	UserKey string
}

// QuotedMessage 是用户「回复/引用」的那条原消息。
type QuotedMessage struct {
	SenderName   string
	SenderUserID string
	FromBot      bool
	// OtherBot 只在**确证**这条消息来自另一个机器人（不是 Abee 自己）时为 true。
	// 群里除了 Abee 还挂着 webhook / 告警 / 提醒等一串机器人，用户引用它们的卡片再问 Abee
	// 是常规用法（REQ-3732 的 webhook 卡片就是这么来的）；此前一律标成
	// 「Abee（你自己之前的回复）」，等于告诉模型别人的内容是它自己说过的话。
	// 拿不准时保持 false（沿用旧标注），不猜。
	OtherBot bool
	Text     string
}

// LarkMessage 是从 Lark 读回的一条消息的最小字段集。
type LarkMessage struct {
	Deleted      bool
	ChatID       string
	CreatedAt    time.Time
	SenderID     string
	SenderIDType string
	SenderType   string // "user" | "app"
	MsgType      string
	Content      string // 原始 JSON 正文
}

// LarkMessageLookup 按 message_id 读取消息，用于取引用消息原文。需要 im:message:readonly。
type LarkMessageLookup interface {
	GetMessage(ctx context.Context, messageID string) (LarkMessage, error)
}

type messageGetter interface {
	Get(context.Context, *larkim.GetMessageReq, ...larkcore.RequestOptionFunc) (*larkim.GetMessageResp, error)
}

type sdkLarkMessageLookup struct {
	messages messageGetter
}

// NewSDKLarkMessageLookup 用官方 SDK 客户端读取消息。
func NewSDKLarkMessageLookup(client *lark.Client) LarkMessageLookup {
	if client == nil {
		return nil
	}
	return &sdkLarkMessageLookup{messages: client.Im.V1.Message}
}

func (l *sdkLarkMessageLookup) GetMessage(ctx context.Context, messageID string) (LarkMessage, error) {
	req := larkim.NewGetMessageReqBuilder().
		MessageId(strings.TrimSpace(messageID)).
		UserIdType("open_id").
		Build()
	resp, err := l.messages.Get(ctx, req)
	if err != nil {
		return LarkMessage{}, &dependencyError{operation: "get Lark message", cause: err}
	}
	if resp == nil || !resp.Success() || resp.Data == nil || len(resp.Data.Items) == 0 || resp.Data.Items[0] == nil {
		return LarkMessage{}, errors.New("get Lark message: invalid response")
	}
	item := resp.Data.Items[0]
	out := LarkMessage{MsgType: valueOrEmpty(item.MsgType), Deleted: item.Deleted != nil && *item.Deleted}
	out.ChatID = valueOrEmpty(item.ChatId)
	if ms, parseErr := strconv.ParseInt(valueOrEmpty(item.CreateTime), 10, 64); parseErr == nil && ms > 0 {
		out.CreatedAt = time.UnixMilli(ms)
	}
	if item.Body != nil {
		out.Content = valueOrEmpty(item.Body.Content)
	}
	if item.Sender != nil {
		out.SenderID = valueOrEmpty(item.Sender.Id)
		out.SenderIDType = valueOrEmpty(item.Sender.IdType)
		out.SenderType = valueOrEmpty(item.Sender.SenderType)
	}
	return out, nil
}

func NewLarkMessageLookup(config LarkChannelConfig) (LarkMessageLookup, error) {
	normalized, err := normalizeLarkChannelConfig(config)
	if err != nil {
		return nil, err
	}
	return NewSDKLarkMessageLookup(newLarkAPIClient(normalized)), nil
}

// UploadFile 是要交给 limen 沙箱的一份附件（已从 Lark 下载到内存）。
type UploadFile struct {
	Name string
	Data []byte
}

// LarkResourceLookup 下载消息里的图片/文件（im/v1/messages/:id/resources/:key）。
// 注意不是 im/v1/images/:key——那个只能取应用自己上传的图，取不到用户发在消息里的。
type LarkResourceLookup interface {
	GetMessageResource(ctx context.Context, messageID string, attachment LarkAttachment) (UploadFile, error)
}

type messageResourceGetter interface {
	Get(context.Context, *larkim.GetMessageResourceReq, ...larkcore.RequestOptionFunc) (*larkim.GetMessageResourceResp, error)
}

type sdkLarkResourceLookup struct {
	resources messageResourceGetter
}

// NewSDKLarkResourceLookup 用官方 SDK 客户端下载消息资源。
func NewSDKLarkResourceLookup(client *lark.Client) LarkResourceLookup {
	if client == nil {
		return nil
	}
	return &sdkLarkResourceLookup{resources: client.Im.V1.MessageResource}
}

// NewLarkResourceLookup builds the official SDK-backed message resource reader
// from the same bot credentials used by the interactive channel.
func NewLarkResourceLookup(config LarkChannelConfig) (LarkResourceLookup, error) {
	normalized, err := normalizeLarkChannelConfig(config)
	if err != nil {
		return nil, err
	}
	return NewSDKLarkResourceLookup(newLarkAPIClient(normalized)), nil
}

// maxAttachmentBytes 单个附件上限；limen 侧另有 UploadsConfig 校验，这里只防止把内存撑爆。
const maxAttachmentBytes = 20 << 20

func (l *sdkLarkResourceLookup) GetMessageResource(ctx context.Context, messageID string, attachment LarkAttachment) (UploadFile, error) {
	req := larkim.NewGetMessageResourceReqBuilder().
		MessageId(strings.TrimSpace(messageID)).
		FileKey(strings.TrimSpace(attachment.Key)).
		Type(attachment.Type).
		Build()
	resp, err := l.resources.Get(ctx, req)
	if err != nil {
		return UploadFile{}, &dependencyError{operation: "get Lark message resource", cause: err}
	}
	if resp == nil || !resp.Success() || resp.File == nil {
		if resp != nil {
			return UploadFile{}, fmt.Errorf("get Lark message resource: code=%d", resp.Code)
		}
		return UploadFile{}, errors.New("get Lark message resource: invalid response")
	}
	data, err := io.ReadAll(io.LimitReader(resp.File, maxAttachmentBytes+1))
	if err != nil {
		return UploadFile{}, &dependencyError{operation: "read Lark message resource", cause: err}
	}
	name := strings.TrimSpace(attachment.Name)
	if name == "" {
		name = strings.TrimSpace(resp.FileName)
	}
	if len(data) > maxAttachmentBytes {
		// 超限是用户自己能解决的事，原因必须带到用户面前。2026-09-23 群里发 23 MB 的图，
		// 这里只报一句 exceeds bytes 被当普通失败吞掉，模型只好猜"格式不对，请转 PNG"——猜错了。
		label := name
		if label == "" {
			label = "这个附件"
		}
		return UploadFile{}, fmt.Errorf("%w: %s 超过 %d MB（Abee 单个附件上限），请压缩或裁剪后再发", ErrAttachmentTooLarge, label, maxAttachmentBytes>>20)
	}
	// 图片一律以**内容**为准定名：Lark 的 image 消息基本不带文件名，带了也可能与内容对不上。
	if attachment.Type == "image" {
		ext, ok := sniffImageExtension(data)
		if !ok {
			return UploadFile{}, fmt.Errorf("%w: %s 图片（Abee 只能读 PNG / JPG / GIF / WebP）", ErrUnsupportedAttachment, describeImageFormat(data))
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if base == "" {
			base = attachment.Type + "_" + shortKey(attachment.Key)
		}
		name = base + ext
	}
	if name == "" {
		name = attachment.Type + "_" + shortKey(attachment.Key)
	}
	// 最后一道闸：扩展名 limen 收不收。收不了就当场说清楚，别让它到 /uploads 去换一个 422 回来。
	if ext := strings.ToLower(filepath.Ext(name)); !uploadableExtensions[ext] {
		what := ext
		if what == "" {
			what = "没有扩展名"
		}
		return UploadFile{}, fmt.Errorf("%w: %s（%s 这类文件 Abee 收不了）", ErrUnsupportedAttachment, name, what)
	}
	return UploadFile{Name: name, Data: data}, nil
}

func shortKey(key string) string {
	key = strings.TrimPrefix(strings.TrimPrefix(key, "img_"), "file_")
	if len(key) > 8 {
		return key[:8]
	}
	return key
}

// uploadableExtensions 是 limen `/uploads` 真正收的扩展名。
//
// 2026-09-23 逐个实测（POST /limen/api/v1/uploads）：
//
//	放行 → .png .jpg .jpeg .gif .webp .txt .md .csv .html .pdf
//	422  → .bmp .tiff .heic .avif .svg，以及**没有扩展名**（"文件类型不允许: x (扩展名 )"）
//
// 它按**扩展名**判，不看内容。这两件事合起来正是「图片时好时坏」的成因：
// 名字对了内容不对，limen 照收不误、模型却读不出来；名字不对，limen 直接 422 把整轮打挂。
var uploadableExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".txt": true, ".md": true, ".csv": true, ".html": true, ".pdf": true,
	".xls": true, ".xlsx": true,
}

// ErrAttachmentTooLarge 表示附件超过 maxAttachmentBytes；与 ErrUnsupportedAttachment 一样，
// 原因要原样转达给用户（他能自己压缩/裁剪），不能只当一次普通下载失败。
var ErrAttachmentTooLarge = errors.New("attachment too large")

// ErrUnsupportedAttachment 表示这个附件的真实格式 limen 收不了。
// 带上人话原因，一路传到给用户的回复里——让用户知道"换成 PNG 再发"，
// 比给他一句「处理失败」有用得多。
var ErrUnsupportedAttachment = errors.New("unsupported attachment")

// sniffImageExtension 按魔数认图片的真实格式，只认 limen 收得下的那几种。
//
// **认不出来的一律不冒名顶替。** 老实现默认返回 ".png"：HEIC / AVIF / BMP / TIFF 的字节
// 被安上 .png 的名字，limen 按扩展名放行、模型拿到手却解不开，用户看到的是莫名其妙的
// 「识别不了这张图」。宁可当场说"这个格式不支持"，也不要把问题推到下游。
func sniffImageExtension(data []byte) (string, bool) {
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return ".png", true
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return ".jpg", true
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return ".gif", true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp", true
	default:
		return "", false
	}
}

// describeImageFormat 尽力认出"它到底是什么"，只为把话说清楚，不参与放行判断。
func describeImageFormat(data []byte) string {
	switch {
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && (string(data[8:12]) == "heic" || string(data[8:12]) == "heix" || string(data[8:12]) == "hevc" || string(data[8:12]) == "mif1"):
		return "HEIC"
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && string(data[8:12]) == "avif":
		return "AVIF"
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return "BMP"
	case len(data) >= 4 && (string(data[:4]) == "II*\x00" || string(data[:4]) == "MM\x00*"):
		return "TIFF"
	case len(data) >= 5 && strings.HasPrefix(strings.TrimSpace(string(data[:min(len(data), 256)])), "<svg"):
		return "SVG"
	default:
		return "未知格式"
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// SessionIssuer 为反查到的 Codrive 用户签发可作为 X-Limen-Codrive-Token 的会话凭证，
// 让 Abee 经 limen → agent-mcp 以**本人**身份读写平台（而不是一把固定的服务凭证）。
type SessionIssuer interface {
	IssueSession(ctx context.Context, identity UserIdentity) (string, error)
}

// SessionIssuerFunc 让一个闭包满足 SessionIssuer。
type SessionIssuerFunc func(ctx context.Context, identity UserIdentity) (string, error)

func (f SessionIssuerFunc) IssueSession(ctx context.Context, identity UserIdentity) (string, error) {
	return f(ctx, identity)
}

// cachedSessionIssuer 按用户缓存已签发的会话，到期前 reuseMargin 重签；避免每条消息都写一次会话。
type cachedSessionIssuer struct {
	inner       SessionIssuer
	ttl         time.Duration
	reuseMargin time.Duration
	now         func() time.Time
	mu          sync.Mutex
	entries     map[string]cachedSession
}

type cachedSession struct {
	token   string
	expires time.Time
}

// NewCachedSessionIssuer 包一层缓存：同一用户在 ttl-1 分钟内复用同一会话。ttl 必须与签发方一致。
func NewCachedSessionIssuer(inner SessionIssuer, ttl time.Duration) SessionIssuer {
	if inner == nil {
		return nil
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	margin := time.Minute
	if ttl <= 2*margin {
		margin = ttl / 4
	}
	return &cachedSessionIssuer{inner: inner, ttl: ttl, reuseMargin: margin, now: time.Now, entries: make(map[string]cachedSession)}
}

func (c *cachedSessionIssuer) IssueSession(ctx context.Context, identity UserIdentity) (string, error) {
	key := strings.TrimSpace(identity.UserID)
	if key == "" {
		return "", errors.New("session issuer requires a Codrive user id")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if entry, ok := c.entries[key]; ok && now.Add(c.reuseMargin).Before(entry.expires) {
		return entry.token, nil
	}
	token, err := c.inner.IssueSession(ctx, identity)
	if err != nil {
		return "", err
	}
	c.entries[key] = cachedSession{token: token, expires: now.Add(c.ttl)}
	// 顺手清掉已过期的，别让离开的用户越攒越多。
	for k, entry := range c.entries {
		if !now.Before(entry.expires) {
			delete(c.entries, k)
		}
	}
	return token, nil
}

package larkabee

import (
	"encoding/json"
	"strings"
)

// LarkAttachment 是消息里携带的图片/文件（post 富文本里的 img/media 标签，或独立的 image/file 消息）。
type LarkAttachment struct {
	Type string // "image" | "file"
	Key  string // image_key / file_key，用 im/v1/messages/:id/resources/:key 下载
	Name string // 文件名（图片通常没有）
}

// ExtractLarkMessageAttachments extracts files/images from persisted message
// history using the same parser as the interactive Lark worker.
func ExtractLarkMessageAttachments(msgType, raw string) []LarkAttachment {
	switch strings.TrimSpace(msgType) {
	case "post":
		return parsePostContent(raw, nil).Attachments
	case "image", "file", "media", "video":
		return parseSingleAttachment(strings.TrimSpace(msgType), raw)
	default:
		return nil
	}
}

// LarkMessageHasTranscript accepts audio only when history already contains
// recognizable text; it never submits raw audio to Limen.
func LarkMessageHasTranscript(msgType, raw string) bool {
	if strings.TrimSpace(msgType) != "audio" {
		return false
	}
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return false
	}
	return larkTranscriptText(value)
}

func larkTranscriptText(value any) bool {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if strings.EqualFold(key, "text") || strings.Contains(strings.ToLower(key), "transcript") {
				if text, ok := child.(string); ok && strings.TrimSpace(text) != "" {
					return true
				}
			}
			if larkTranscriptText(child) {
				return true
			}
		}
	case []any:
		for _, child := range node {
			if larkTranscriptText(child) {
				return true
			}
		}
	}
	return false
}

// parsedPost 是对 Lark post（富文本）消息事件正文的解析结果。
type parsedPost struct {
	Text        string
	Attachments []LarkAttachment
}

// parsePostContent 解析 im.message.receive_v1 事件里 post 类型的 content。
//
// 为什么不用 SDK 的 normalize.ParseContent：事件里的 post 正文是 {"title":..,"content":[[...]]}
// 顶层裸结构（不像 API 返回那样包一层 zh_cn），SDK 只认包了语言层的形状，事件格式直接
// 退化成 "[rich text message]"，正文、@ 和图片 key 全丢（2026-09-18 群里实测）。
//
// bot 是机器人自身的标识集合（id 与显示名都收）：正文里 @机器人 的 at 标签剥掉，
// 其他人的 at 渲染成「@姓名」。
//
// 为什么连名字一起比：post 正文里 at 标签的 user_id 用的是哪种 id 形态（open_id /
// user_id / union_id）不由我们决定，只按 id 比对漏一种就会把「@Abee」留在正文里
// （2026-09-18 实测漏过一次）。两个标识都来自事件自带的 mentions 里标了 IsBot 的那条，
// 不是猜出来的常量。
func parsePostContent(raw string, bot map[string]struct{}) parsedPost {
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil || root == nil {
		return parsedPost{}
	}
	body := root
	if _, ok := root["content"]; !ok {
		// API 形状：{"zh_cn":{"title":..,"content":[[...]]}}，取第一个语言层。
		for _, v := range root {
			if m, ok := v.(map[string]any); ok {
				body = m
				break
			}
		}
	}
	paragraphs, _ := body["content"].([]any)
	var out parsedPost
	var lines []string
	if title, _ := body["title"].(string); strings.TrimSpace(title) != "" {
		lines = append(lines, strings.TrimSpace(title))
	}
	for _, p := range paragraphs {
		elements, ok := p.([]any)
		if !ok {
			continue
		}
		var parts []string
		for _, e := range elements {
			el, ok := e.(map[string]any)
			if !ok {
				continue
			}
			tag, _ := el["tag"].(string)
			text, _ := el["text"].(string)
			switch tag {
			case "text", "md":
				parts = append(parts, text)
			case "a":
				href, _ := el["href"].(string)
				switch {
				case text != "" && href != "":
					parts = append(parts, text+"("+href+")")
				case href != "":
					parts = append(parts, href)
				default:
					parts = append(parts, text)
				}
			case "at":
				userID, _ := el["user_id"].(string)
				name, _ := el["user_name"].(string)
				if isBotMention(bot, userID, name) {
					continue
				}
				switch {
				case userID == "all" || userID == "all_members":
					parts = append(parts, "@所有人")
				case name != "":
					parts = append(parts, "@"+name)
				}
			case "img":
				if key, _ := el["image_key"].(string); key != "" {
					out.Attachments = append(out.Attachments, LarkAttachment{Type: "image", Key: key})
				}
			case "media":
				if key, _ := el["file_key"].(string); key != "" {
					name, _ := el["file_name"].(string)
					out.Attachments = append(out.Attachments, LarkAttachment{Type: "file", Key: key, Name: name})
				}
			case "code_block":
				parts = append(parts, "\n```\n"+text+"\n```\n")
			default:
				parts = append(parts, text)
			}
		}
		if line := strings.TrimSpace(strings.Join(parts, "")); line != "" {
			lines = append(lines, line)
		}
	}
	out.Text = strings.TrimSpace(strings.Join(lines, "\n"))
	return out
}

func isBotMention(bot map[string]struct{}, userID, name string) bool {
	for _, key := range []string{strings.TrimSpace(userID), strings.TrimSpace(name)} {
		if key == "" {
			continue
		}
		if _, ok := bot[key]; ok {
			return true
		}
	}
	return false
}

// parseSingleAttachment 解析 image / file 类型消息（整条消息就是一张图或一个文件）。
func parseSingleAttachment(msgType, raw string) []LarkAttachment {
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil
	}
	switch msgType {
	case "image":
		if key, _ := body["image_key"].(string); key != "" {
			return []LarkAttachment{{Type: "image", Key: key}}
		}
	case "file", "media", "audio", "video":
		if key, _ := body["file_key"].(string); key != "" {
			name, _ := body["file_name"].(string)
			return []LarkAttachment{{Type: "file", Key: key, Name: name}}
		}
	}
	return nil
}

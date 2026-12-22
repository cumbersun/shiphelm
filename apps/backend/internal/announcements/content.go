// @description Shared draft/publication normalization used by persistence and publish confirmation.
package announcements

import (
	"github.com/google/uuid"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxBodyCharacters = 50000

var markdownLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
var htmlTag = regexp.MustCompile(`<[^>]*>`)

func excerpt(body string) string {
	body = markdownLink.ReplaceAllString(body, "$1")
	body = htmlTag.ReplaceAllString(body, "")
	body = strings.NewReplacer("#", " ", "*", " ", "`", " ", "_", " ", "|", " ", ">", " ").Replace(body)
	body = strings.Join(strings.Fields(body), " ")
	r := []rune(body)
	if len(r) > 160 {
		r = r[:160]
	}
	return string(r)
}

type ValidationError struct{ FieldErrors map[string]string }

func (e *ValidationError) Error() string { return "请检查表单内容" }
func fieldError(field, message string) error {
	return &ValidationError{FieldErrors: map[string]string{field: message}}
}
func Normalize(c Content, publish bool, now time.Time) (Content, error) {
	c.Title = strings.TrimSpace(c.Title)
	c.Summary = strings.TrimSpace(c.Summary)
	c.Body = strings.TrimSpace(c.Body)
	c.BannerText = strings.TrimSpace(c.BannerText)
	if c.BannerExpiresAt != nil {
		end := c.BannerExpiresAt.UTC().Truncate(time.Microsecond)
		c.BannerExpiresAt = &end
	}
	valid := map[string]bool{"maintenance": true, "incident": true, "product": true, "release": true, "other": true}
	if !valid[c.Type] {
		return c, fieldError("type", "请选择有效公告类型")
	}
	if c.AudienceMode != "all" && c.AudienceMode != "selected" {
		return c, fieldError("audienceMode", "请选择接收范围")
	}
	for _, v := range []struct {
		field string
		s     string
		n     int
	}{{"title", c.Title, 100}, {"summary", c.Summary, 160}, {"body", c.Body, MaxBodyCharacters}, {"bannerText", c.BannerText, 80}} {
		if utf8.RuneCountInString(v.s) > v.n {
			return c, fieldError(v.field, "内容超过字数限制")
		}
	}
	ids := map[string]bool{}
	for _, id := range c.RecipientIDs {
		if _, e := uuid.Parse(id); e != nil {
			return c, fieldError("recipientIds", "接收人标识无效")
		}
		ids[id] = true
	}
	c.RecipientIDs = []string{}
	if c.AudienceMode == "selected" {
		for id := range ids {
			c.RecipientIDs = append(c.RecipientIDs, id)
		}
		sort.Strings(c.RecipientIDs)
	}
	if publish {
		if c.Title == "" {
			return c, fieldError("title", "请填写标题")
		}
		if c.Body == "" {
			return c, fieldError("body", "请填写正文")
		}
		if c.AudienceMode == "selected" && len(c.RecipientIDs) == 0 {
			return c, fieldError("recipientIds", "请选择至少一位接收人")
		}
		if c.BannerEnabled && c.BannerText == "" {
			return c, fieldError("bannerText", "请填写横幅文案")
		}
		if c.BannerEnabled && (c.BannerExpiresAt == nil || !c.BannerExpiresAt.After(now)) {
			return c, fieldError("bannerExpiresAt", "请选择未来的结束时间")
		}
		if c.Summary == "" {
			c.Summary = excerpt(c.Body)
		}
	}
	if !c.BannerEnabled {
		c.BannerText = ""
		c.BannerExpiresAt = nil
	}
	return c, nil
}

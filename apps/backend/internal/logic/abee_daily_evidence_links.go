package logic

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/repo"
)

var abeeDailyNamedSourceLink = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)

func safeAbeeDailyEvidenceURL(raw string) bool {
	if strings.ContainsAny(raw, " \t\r\n()<>[]\\\"`") {
		return false
	}
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Hostname() != "" && parsed.User == nil
}

// Links are evidence metadata, not model output. Keep only explicitly named
// links from the selected, current source messages; never infer labels from IDs.
func abeeDailyEvidenceLinks(in AbeeDailySummaryInput, sources []string) []repo.AbeeDailyEvidenceLink {
	var links []repo.AbeeDailyEvidenceLink
	for _, m := range in.Messages {
		if m.ChatID != in.ChatID || m.Deleted || containsAbeeDailySource(in.RecalledMessageIDs, m.MessageID) || !containsAbeeDailySource(sources, m.MessageID) {
			continue
		}
		add := func(label, href string) {
			label = strings.TrimSpace(label)
			if utf8.RuneCountInString(label) < 2 || !safeAbeeDailyEvidenceURL(href) {
				return
			}
			links = append(links, repo.AbeeDailyEvidenceLink{Label: label, URL: href, SourceMessageID: m.MessageID})
		}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case string:
				for _, match := range abeeDailyNamedSourceLink.FindAllStringSubmatch(x, -1) {
					add(match[1], match[2])
				}
			case []any:
				for _, item := range x {
					walk(item)
				}
			case map[string]any:
				if x["tag"] == "a" {
					label, _ := x["text"].(string)
					href, _ := x["href"].(string)
					add(label, href)
				}
				for _, item := range x {
					walk(item)
				}
			}
		}
		var content any
		if json.Unmarshal([]byte(m.Body.Content), &content) == nil {
			walk(content)
		} else {
			walk(m.Body.Content)
		}
	}
	return links
}

// Exact, unambiguous visible labels may regain their original destination.
// Re-check persisted metadata so old drafts and unrelated sources stay inert.
func renderAbeeDailyEvidenceLinks(text string, links []repo.AbeeDailyEvidenceLink, sources []string) string {
	destinations := map[string]string{}
	add := func(label, href string) {
		if prior, ok := destinations[label]; ok && prior != href {
			destinations[label] = ""
		} else if !ok {
			destinations[label] = href
		}
	}
	for _, link := range links {
		if !containsAbeeDailySource(sources, link.SourceMessageID) || utf8.RuneCountInString(link.Label) < 2 || !safeAbeeDailyEvidenceURL(link.URL) {
			continue
		}
		label := abeeDailyFactText(link.Label)
		add(label, link.URL)
		// A rewritten title can still name the exact object code supplied by
		// this source. Keep that stable anchor, with the same ambiguity rules.
		if isAbeeDailyObjectURL(link.URL) {
			codes := abeeDailyObjectCode.FindAllString(label, -1)
			if len(codes) == 1 {
				add(codes[0], link.URL)
			}
		}
	}
	labels := make([]string, 0, len(destinations))
	for label, href := range destinations {
		if href != "" {
			labels = append(labels, label)
		}
	}
	sort.Slice(labels, func(i, j int) bool {
		if len(labels[i]) == len(labels[j]) {
			return labels[i] < labels[j]
		}
		return len(labels[i]) > len(labels[j])
	})
	var out strings.Builder
	for i := 0; i < len(text); {
		matched := false
		for _, label := range labels {
			end := i + len(label)
			if asciiEvidenceWord(label[0]) && i > 0 && asciiEvidenceWord(text[i-1]) {
				continue
			}
			if end <= len(text) && asciiEvidenceWord(label[len(label)-1]) && end < len(text) && asciiEvidenceWord(text[end]) {
				continue
			}
			if strings.HasPrefix(text[i:], label) {
				out.WriteString("[" + label + "](" + destinations[label] + ")")
				i += len(label)
				matched = true
				break
			}
		}
		if !matched {
			out.WriteByte(text[i])
			i++
		}
	}
	return out.String()
}

func asciiEvidenceWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

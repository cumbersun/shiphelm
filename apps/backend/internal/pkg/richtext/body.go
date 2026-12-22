// Package richtext normalizes explicitly formatted business descriptions for Web and MCP.
package richtext

import (
	"bytes"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	renderer "github.com/yuin/goldmark/renderer/html"
	nethtml "golang.org/x/net/html"
)

type Options struct{ AllowedImageHosts []string }

// Normalize preserves legacy text when no format is provided. HTML is always sanitized.
func Normalize(body, format string, options ...Options) (string, error) {
	if format != "" && format != "text" && format != "markdown" && format != "html" {
		return "", fmt.Errorf("unsupported body format")
	}
	if body == "" {
		return "", nil
	}
	switch format {
	case "":
		if !strings.Contains(body, "<") {
			return body, nil
		}
	case "text":
		return "<p>" + strings.ReplaceAll(html.EscapeString(body), "\n", "<br/>") + "</p>", nil
	case "markdown":
		var out bytes.Buffer
		if err := goldmark.New(goldmark.WithRendererOptions(renderer.WithUnsafe())).Convert([]byte(body), &out); err != nil {
			return "", err
		}
		body = out.String()
	case "html":
	default:
		return "", fmt.Errorf("unsupported body format")
	}
	doc, err := nethtml.Parse(strings.NewReader(body))
	if err != nil {
		return "", err
	}
	var out strings.Builder
	trustedImages := map[string]bool{}
	for _, option := range options {
		for _, host := range option.AllowedImageHosts {
			trustedImages[strings.ToLower(strings.TrimSpace(host))] = true
		}
	}
	var visit func(*nethtml.Node)
	allowed := map[string]bool{"p": true, "br": true, "strong": true, "em": true, "b": true, "i": true, "u": true, "s": true, "del": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "ul": true, "ol": true, "li": true, "blockquote": true, "pre": true, "code": true, "a": true, "hr": true, "table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true}
	drop := map[string]bool{"script": true, "style": true, "iframe": true, "object": true, "embed": true, "svg": true, "math": true, "template": true}
	visit = func(n *nethtml.Node) {
		if n.Type == nethtml.TextNode {
			out.WriteString(html.EscapeString(n.Data))
			return
		}
		if n.Type == nethtml.CommentNode || drop[n.Data] {
			return
		}
		if n.Type == nethtml.ElementNode && n.Data == "img" {
			src, alt := "", ""
			for _, a := range n.Attr {
				switch a.Key {
				case "src":
					src = strings.TrimSpace(a.Val)
				case "alt":
					alt = a.Val
				}
			}
			u, e := url.Parse(src)
			if e == nil && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && trustedImages[strings.ToLower(u.Hostname())] {
				out.WriteString(`<img src="` + html.EscapeString(u.String()) + `" alt="` + html.EscapeString(alt) + `">`)
			}
			return
		}
		tag := n.Type == nethtml.ElementNode && allowed[n.Data]
		if tag {
			out.WriteString("<" + n.Data)
			if n.Data == "a" {
				for _, a := range n.Attr {
					if a.Key == "href" {
						u, e := url.Parse(strings.TrimSpace(a.Val))
						if e == nil && (u.Scheme == "" || u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto") {
							out.WriteString(` href="` + html.EscapeString(u.String()) + `"`)
						}
					}
				}
			}
			out.WriteString(">")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
		if tag && n.Data != "br" && n.Data != "hr" {
			out.WriteString("</" + n.Data + ">")
		}
	}
	visit(doc)
	return strings.TrimSpace(out.String()), nil
}

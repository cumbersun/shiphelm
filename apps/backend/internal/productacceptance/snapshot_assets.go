package productacceptance

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/storage"
	"github.com/google/uuid"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ErrSnapshotEvidenceUnavailable = errors.New("frozen report attachment evidence is unavailable")

type AssetSource struct {
	Kind              string `json:"kind"`
	Bucket            string `json:"bucket"`
	PublicURLTemplate string `json:"publicUrlTemplate"`
}
type SnapshotAttachment struct {
	ID              string `json:"id"`
	StorageObjectID string `json:"storageObjectId"`
	Kind            string `json:"kind"`
	Bucket          string `json:"bucket"`
	ObjectKey       string `json:"objectKey"`
	OriginalURL     string `json:"originalUrl"`
	Checksum        string `json:"checksum"`
	FileName        string `json:"fileName"`
	ContentType     string `json:"contentType"`
	SizeBytes       int64  `json:"sizeBytes"`
}
type mediaReference struct {
	URL, Key string
	Source   AssetSource
}

func htmlFields(value any, transform func(string) (string, error)) error {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if text, ok := child.(string); ok && strings.HasSuffix(strings.ToLower(k), "html") {
				updated, err := transform(text)
				if err != nil {
					return err
				}
				v[k] = updated
			} else if err := htmlFields(child, transform); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range v {
			if err := htmlFields(child, transform); err != nil {
				return err
			}
		}
	}
	return nil
}
func parseReportHTML(text string) ([]*html.Node, error) {
	return html.ParseFragment(strings.NewReader(text), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
}
func visitHTML(n *html.Node, visit func(*html.Node) error) error {
	if err := visit(n); err != nil {
		return err
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if err := visitHTML(child, visit); err != nil {
			return err
		}
	}
	return nil
}
func snapshotMediaReferences(content []byte, sources []AssetSource) ([]mediaReference, error) {
	var value any
	if err := json.Unmarshal(content, &value); err != nil {
		return nil, err
	}
	refs := []mediaReference{}
	seen := map[string]bool{}
	err := htmlFields(value, func(text string) (string, error) {
		nodes, err := parseReportHTML(text)
		if err != nil {
			return "", err
		}
		for _, node := range nodes {
			if err := visitHTML(node, func(n *html.Node) error {
				if n.Type != html.ElementNode {
					return nil
				}
				if n.Data == "iframe" || n.Data == "object" || n.Data == "embed" {
					return ErrSnapshotEvidenceUnavailable
				}
				for _, a := range n.Attr {
					if a.Key == "srcset" && strings.TrimSpace(a.Val) != "" {
						return ErrSnapshotEvidenceUnavailable
					}
					media := (a.Key == "src" && (n.Data == "img" || n.Data == "video" || n.Data == "source" || n.Data == "audio")) || a.Key == "poster"
					link := n.Data == "a" && a.Key == "href"
					if (!media && !link) || strings.TrimSpace(a.Val) == "" {
						continue
					}
					found := false
					for _, source := range sources {
						key, err := storage.ObjectKeyFromPublicURL(a.Val, source.PublicURLTemplate)
						if err != nil {
							continue
						}
						found = true
						if !seen[a.Val] {
							refs = append(refs, mediaReference{a.Val, key, source})
							seen[a.Val] = true
						}
						break
					}
					if media && !found {
						return ErrSnapshotEvidenceUnavailable
					}
				}
				return nil
			}); err != nil {
				return "", err
			}
		}
		return text, nil
	})
	return refs, err
}
func (s *Store) freezeReportAssets(ctx context.Context, content []byte, submittedBy string, submittedAt time.Time, sources []AssetSource) ([]SnapshotAttachment, error) {
	refs, err := snapshotMediaReferences(content, sources)
	if err != nil {
		return nil, err
	}
	attachments := []SnapshotAttachment{}
	for _, ref := range refs {
		var object struct {
			ID, ObjectKey, Bucket, Checksum, ContentType, CreatedBy string
			SizeBytes                                               int64
			CreatedAt, UpdatedAt                                    time.Time
			Extra                                                   json.RawMessage
		}
		result := s.db.WithContext(ctx).Raw(`SELECT id,object_key,bucket,COALESCE(checksum,'') AS checksum,COALESCE(content_type,'application/octet-stream') AS content_type,COALESCE(created_by::text,'') AS created_by,COALESCE(size_bytes,0) AS size_bytes,created_at,updated_at,extra FROM storage_objects WHERE bucket=? AND object_key=? AND status='ACTIVE' AND deleted_at IS NULL FOR SHARE`, ref.Source.Bucket, ref.Key).Scan(&object)
		if result.Error != nil {
			return nil, result.Error
		}
		checksum := strings.TrimPrefix(object.Checksum, "sha256:")
		digest, e := hex.DecodeString(checksum)
		if result.RowsAffected != 1 || object.CreatedBy != submittedBy || object.CreatedAt.After(submittedAt) || object.UpdatedAt.After(submittedAt) || e != nil || len(digest) != 32 || object.SizeBytes < 0 {
			return nil, ErrSnapshotEvidenceUnavailable
		}
		var extra struct {
			FileName string `json:"fileName"`
		}
		_ = json.Unmarshal(object.Extra, &extra)
		if extra.FileName == "" {
			extra.FileName = path.Base(object.ObjectKey)
		}
		attachments = append(attachments, SnapshotAttachment{ID: uuid.NewString(), StorageObjectID: object.ID, Kind: ref.Source.Kind, Bucket: object.Bucket, ObjectKey: object.ObjectKey, OriginalURL: ref.URL, Checksum: strings.ToLower(checksum), FileName: extra.FileName, ContentType: object.ContentType, SizeBytes: object.SizeBytes})
	}
	return attachments, nil
}

// RewriteSnapshotContent never returns direct object URLs or signed storage
// links. HTML is sanitized after rewriting; unproven media fails closed.
func RewriteSnapshotContent(content []byte, attachments []SnapshotAttachment, link func(string) string) (json.RawMessage, error) {
	if link == nil {
		return nil, ErrInvalidInput
	}
	byURL := map[string]string{}
	for _, a := range attachments {
		byURL[a.OriginalURL] = link(a.ID)
	}
	var value any
	if err := json.Unmarshal(content, &value); err != nil {
		return nil, err
	}
	err := htmlFields(value, func(text string) (string, error) {
		nodes, err := parseReportHTML(text)
		if err != nil {
			return "", err
		}
		for _, node := range nodes {
			if err := visitHTML(node, func(n *html.Node) error {
				if n.Type == html.TextNode {
					n.Data = replaceSnapshotURLs(n.Data, byURL)
				}
				attrs := []html.Attribute{}
				for _, a := range n.Attr {
					if a.Key == "srcset" {
						continue
					}
					media := (a.Key == "src" && (n.Data == "img" || n.Data == "video" || n.Data == "source" || n.Data == "audio")) || a.Key == "poster"
					if replacement, ok := byURL[a.Val]; ok {
						a.Val = replacement
					} else if media && a.Val != "" {
						return ErrSnapshotEvidenceUnavailable
					} else {
						a.Val = replaceSnapshotURLs(a.Val, byURL)
					}
					attrs = append(attrs, a)
				}
				n.Attr = attrs
				return nil
			}); err != nil {
				return "", err
			}
		}
		var rendered bytes.Buffer
		for _, node := range nodes {
			if !sanitizeSnapshotNode(node) {
				continue
			}
			if err := html.Render(&rendered, node); err != nil {
				return "", fmt.Errorf("render report: %w", err)
			}
		}
		return rendered.String(), nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(redactSnapshotURLs(value, byURL))
}

func replaceSnapshotURLs(text string, urls map[string]string) string {
	keys := make([]string, 0, len(urls))
	for key := range urls {
		if key != "" {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	for _, key := range keys {
		text = strings.ReplaceAll(text, key, urls[key])
	}
	return text
}
func redactSnapshotURLs(value any, urls map[string]string) any {
	switch v := value.(type) {
	case string:
		return replaceSnapshotURLs(v, urls)
	case map[string]any:
		for key, child := range v {
			v[key] = redactSnapshotURLs(child, urls)
		}
	case []any:
		for i, child := range v {
			v[i] = redactSnapshotURLs(child, urls)
		}
	}
	return value
}

func sanitizeSnapshotNode(n *html.Node) bool {
	if n.Type == html.CommentNode {
		return false
	}
	if n.Type == html.ElementNode {
		switch n.Data {
		case "script", "style", "iframe", "object", "embed", "form", "input", "meta", "link", "svg", "math":
			return false
		}
		allowed := " p br div span strong b em i u s del blockquote code pre ul ol li table thead tbody tr td th h1 h2 h3 h4 h5 h6 a img video audio source hr "
		if !strings.Contains(allowed, " "+n.Data+" ") {
			n.Data = "span"
			n.DataAtom = atom.Span
		}
		attrs := []html.Attribute{}
		for _, a := range n.Attr {
			keep := false
			switch a.Key {
			case "alt", "title":
				keep = true
			case "src", "poster":
				keep = n.Data == "img" || n.Data == "video" || n.Data == "audio" || n.Data == "source"
			case "controls":
				keep = n.Data == "video" || n.Data == "audio"
			case "colspan", "rowspan", "width", "height":
				v, err := strconv.Atoi(a.Val)
				keep = err == nil && v > 0 && v <= 4096
			case "href":
				parsed, err := url.Parse(strings.TrimSpace(a.Val))
				if err == nil {
					scheme := strings.ToLower(parsed.Scheme)
					keep = n.Data == "a" && (scheme == "" || scheme == "http" || scheme == "https" || scheme == "mailto")
				}
			}
			if keep {
				attrs = append(attrs, a)
			}
		}
		n.Attr = attrs
	}
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		if !sanitizeSnapshotNode(child) {
			n.RemoveChild(child)
		}
		child = next
	}
	return true
}

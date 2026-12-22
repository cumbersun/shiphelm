package storage

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

const publicObjectKeyMarker = "__codrive_object_key__"

// ObjectKeyFromPublicURL converts a managed public object URL back to its
// storage key. The configured value can be either a base URL or a template
// containing {key}. Scheme, host and path prefix must all match, so callers
// cannot use a persisted attachment URL to read arbitrary storage objects.
func ObjectKeyFromPublicURL(rawURL, publicURLTemplate string) (string, error) {
	target, err := parseManagedPublicURL(rawURL)
	if err != nil {
		return "", err
	}

	template := strings.TrimSpace(publicURLTemplate)
	if template == "" {
		return "", fmt.Errorf("public url template is not configured")
	}

	hasMarker := strings.Contains(template, "{key}")
	if hasMarker {
		template = strings.Replace(template, "{key}", publicObjectKeyMarker, 1)
	}
	managed, err := parseManagedPublicURL(template)
	if err != nil {
		return "", fmt.Errorf("invalid public url template: %w", err)
	}
	if !strings.EqualFold(target.Scheme, managed.Scheme) || !strings.EqualFold(target.Host, managed.Host) {
		return "", fmt.Errorf("attachment url is not managed by configured storage")
	}

	var objectKey string
	if hasMarker {
		markerIndex := strings.Index(managed.Path, publicObjectKeyMarker)
		if markerIndex < 0 {
			return "", fmt.Errorf("public url template must contain key in path")
		}
		prefix := managed.Path[:markerIndex]
		suffix := managed.Path[markerIndex+len(publicObjectKeyMarker):]
		if !strings.HasPrefix(target.Path, prefix) || !strings.HasSuffix(target.Path, suffix) {
			return "", fmt.Errorf("attachment url path is outside configured storage prefix")
		}
		objectKey = strings.TrimSuffix(strings.TrimPrefix(target.Path, prefix), suffix)
	} else {
		basePath := strings.TrimRight(managed.Path, "/")
		if basePath == "" {
			objectKey = strings.TrimPrefix(target.Path, "/")
		} else {
			prefix := basePath + "/"
			if !strings.HasPrefix(target.Path, prefix) {
				return "", fmt.Errorf("attachment url path is outside configured storage prefix")
			}
			objectKey = strings.TrimPrefix(target.Path, prefix)
		}
	}

	objectKey = strings.TrimPrefix(strings.TrimSpace(objectKey), "/")
	cleanKey := path.Clean(objectKey)
	if objectKey == "" || cleanKey == "." || cleanKey != objectKey || strings.HasPrefix(cleanKey, "../") {
		return "", fmt.Errorf("invalid attachment object key")
	}
	return objectKey, nil
}

func parseManagedPublicURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return nil, err
	}
	if parsed.User != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("absolute public url is required")
	}
	if !strings.EqualFold(parsed.Scheme, "https") && !strings.EqualFold(parsed.Scheme, "http") {
		return nil, fmt.Errorf("unsupported public url scheme")
	}
	return parsed, nil
}

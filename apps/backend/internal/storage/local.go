package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type LocalClient struct {
	root   string
	bucket string
}

func NewLocalClient(root, bucket string) *LocalClient {
	return &LocalClient{
		root:   strings.TrimSpace(root),
		bucket: strings.TrimSpace(bucket),
	}
}

func (c *LocalClient) ArtifactCleanupScope() (string, string) { return c.bucket, "" }

func (c *LocalClient) Put(_ context.Context, input PutObjectInput) (ObjectInfo, error) {
	key := cleanObjectKey(input.Key)
	if key == "" {
		return ObjectInfo{}, fmt.Errorf("object key is required")
	}
	fullPath, err := c.fullPath(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return ObjectInfo{}, err
	}
	if err := os.WriteFile(fullPath, input.Body, 0o644); err != nil {
		return ObjectInfo{}, err
	}
	sum := sha256.Sum256(input.Body)
	return ObjectInfo{
		Provider:    "local",
		Bucket:      c.bucket,
		Key:         key,
		ContentType: strings.TrimSpace(input.ContentType),
		SizeBytes:   int64(len(input.Body)),
		Checksum:    "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}

func (c *LocalClient) Get(_ context.Context, key string) ([]byte, error) {
	fullPath, err := c.fullPath(cleanObjectKey(key))
	if err != nil {
		return nil, err
	}
	return os.ReadFile(fullPath)
}

func (c *LocalClient) Delete(_ context.Context, key string) error {
	fullPath, err := c.fullPath(cleanObjectKey(key))
	if err != nil {
		return err
	}
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (c *LocalClient) List(_ context.Context, prefix string) ([]ListedObject, error) {
	prefix = cleanObjectKey(prefix)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	root := strings.TrimSpace(c.root)
	if root == "" {
		return nil, fmt.Errorf("local storage root is required")
	}
	basePath := filepath.Join(root, filepath.FromSlash(prefix))
	objects := make([]ListedObject, 0)
	if _, err := os.Stat(basePath); err != nil {
		if os.IsNotExist(err) {
			return objects, nil
		}
		return nil, err
	}
	if err := filepath.WalkDir(basePath, func(pathName string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, pathName)
		if err != nil {
			return err
		}
		objects = append(objects, ListedObject{Key: filepath.ToSlash(rel), SizeBytes: info.Size()})
		return nil
	}); err != nil {
		return nil, err
	}
	return objects, nil
}

func (c *LocalClient) SignURL(_ context.Context, key string, ttlSeconds int) (string, error) {
	key = cleanObjectKey(key)
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	values := url.Values{}
	if ttlSeconds > 0 {
		values.Set("ttl", fmt.Sprintf("%d", ttlSeconds))
	}
	u := url.URL{Scheme: "local", Host: c.bucket, Path: "/" + key, RawQuery: values.Encode()}
	return u.String(), nil
}

func (c *LocalClient) SignDownloadURL(_ context.Context, key string, ttlSeconds int, contentDisposition, contentType string) (string, error) {
	key = cleanObjectKey(key)
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	values := url.Values{}
	if ttlSeconds > 0 {
		values.Set("ttl", fmt.Sprintf("%d", ttlSeconds))
	}
	if contentDisposition = strings.TrimSpace(contentDisposition); contentDisposition != "" {
		values.Set("content_disposition", contentDisposition)
	}
	if contentType = strings.TrimSpace(contentType); contentType != "" {
		values.Set("content_type", contentType)
	}
	u := url.URL{Scheme: "local", Host: c.bucket, Path: "/" + key, RawQuery: values.Encode()}
	return u.String(), nil
}

func (c *LocalClient) fullPath(key string) (string, error) {
	root := strings.TrimSpace(c.root)
	if root == "" {
		return "", fmt.Errorf("local storage root is required")
	}
	key = cleanObjectKey(key)
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	return filepath.Join(root, filepath.FromSlash(key)), nil
}

func cleanObjectKey(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = strings.TrimPrefix(value, "/")
	cleaned := filepath.ToSlash(filepath.Clean(value))
	if cleaned == "." || strings.HasPrefix(cleaned, "../") || cleaned == ".." {
		return ""
	}
	return cleaned
}

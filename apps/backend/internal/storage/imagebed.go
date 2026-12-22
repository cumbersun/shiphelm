package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
)

// ImageBedObjectKey builds the public-readable object key for a referenced
// asset. Layout: <env>/<spaceID>/<taskID>/<sha256[:8]>-<fileName>.
func ImageBedObjectKey(env, spaceID, taskID, fileName string, content []byte) string {
	sum := sha256.Sum256(content)
	hashShort := hex.EncodeToString(sum[:])[:8]
	cleaned := cleanFilename(fileName)
	if cleaned == "file" {
		cleaned = fmt.Sprintf("%s.bin", hashShort)
	}
	return path.Join(
		cleanSegment(env),
		cleanSegment(spaceID),
		cleanSegment(taskID),
		fmt.Sprintf("%s-%s", hashShort, cleaned),
	)
}

// ImageBedPutInput is the request payload for ImageBedClient.Put.
type ImageBedPutInput struct {
	SpaceID     string
	TaskID      string
	Env         string
	FileName    string
	ContentType string
	Body        []byte
}

// ImageBedPutOutput is the result of an image-bed upload, exposing the
// resolved object key, bucket, mime, and the public URL rendered from the
// configured template.
type ImageBedPutOutput struct {
	ObjectKey string
	Bucket    string
	PublicURL string
	MimeType  string
	SizeBytes int64
	Checksum  string
}

// ImageBedClient wraps its own *S3Client so the image-bed bucket can be
// hosted on a completely separate S3 account / region / endpoint from
// the artifact store. The reference pipeline calls Put to upload agent
// bytes, then renders the persistent public URL.
type ImageBedClient struct {
	cfg     config.ImageBedConf
	backend *S3Client
	bucket  string
	tpl     string
	allow   []string
	max     int
}

// NewImageBedClient builds a fresh S3Client from cfg. S3 uses the AWS SDK
// default credential chain, including container IAM roles. The key arguments
// apply only to the legacy COS provider. Bucket, region and endpoint can be
// configured independently from ObjectStorage.
func NewImageBedClient(cfg config.ImageBedConf, bucket, region, accessKey, secretKey, publicURLTemplate string) (*ImageBedClient, error) {
	if bucket == "" {
		return nil, fmt.Errorf("image bed requires a bucket")
	}
	if region == "" {
		return nil, fmt.Errorf("image bed requires a region")
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "s3"
	}
	backend, err := NewS3Client(S3Config{
		Provider:  provider,
		Bucket:    bucket,
		Region:    region,
		Endpoint:  strings.TrimSpace(cfg.Endpoint),
		BaseURL:   strings.TrimSpace(cfg.BaseURL),
		AccessKey: accessKey,
		SecretKey: secretKey,
		BasePath:  strings.TrimSpace(cfg.BasePath),
	})
	if err != nil {
		return nil, fmt.Errorf("image bed s3 client: %w", err)
	}
	max := cfg.MaxBytes
	if max <= 0 {
		max = 20 << 20
	}
	allow := cfg.AllowedMimePrefixes
	if len(allow) == 0 {
		allow = []string{
			// Raster images only. SVG is excluded: it can embed <script> tags
			// and causes stored XSS when served with its MIME type by a CDN.
			"image/jpeg",
			"image/png",
			"image/gif",
			"image/webp",
			"image/bmp",
			"image/tiff",
			// PDF
			"application/pdf",
			// Plain text & markdown
			"text/plain",
			"text/markdown",
			"text/csv",
			// Word (.doc / .docx)
			"application/msword",
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			// Excel (.xls / .xlsx)
			"application/vnd.ms-excel",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
			// PowerPoint (.ppt / .pptx)
			"application/vnd.ms-powerpoint",
			"application/vnd.openxmlformats-officedocument.presentationml.presentation",
			// Video
			"video/mp4",
			"video/webm",
			"video/quicktime",
			"video/x-msvideo",
			"video/x-matroska",
		}
	}
	if publicURLTemplate == "" {
		publicURLTemplate = fmt.Sprintf("https://%s.s3.%s.amazonaws.com/{key}", bucket, region)
	}
	return &ImageBedClient{
		cfg:     cfg,
		backend: backend,
		bucket:  bucket,
		tpl:     publicURLTemplate,
		allow:   allow,
		max:     max,
	}, nil
}

// ErrImageBedDisabled is returned when the client is constructed without a
// backend; callers should treat it as "feature off" rather than a hard error.
var ErrImageBedDisabled = fmt.Errorf("image bed disabled")

// Put validates the input, derives a stable object key, uploads to the
// image-bed S3 backend, and renders a public URL. Returns ErrImageBedTooLarge
// or ErrImageBedMimeNotAllowed for policy violations.
func (c *ImageBedClient) Put(ctx context.Context, in ImageBedPutInput) (ImageBedPutOutput, error) {
	if c == nil || c.backend == nil {
		return ImageBedPutOutput{}, ErrImageBedDisabled
	}
	if len(in.Body) == 0 {
		return ImageBedPutOutput{}, fmt.Errorf("image bed: empty body")
	}
	if len(in.Body) > c.max {
		return ImageBedPutOutput{}, ErrImageBedTooLarge
	}
	mime := strings.TrimSpace(in.ContentType)
	if mime == "" {
		mime = http.DetectContentType(in.Body)
	} else {
		// Strip "; charset=..." suffix that browsers/clients sometimes tack on.
		if idx := strings.Index(mime, ";"); idx > 0 {
			mime = strings.TrimSpace(mime[:idx])
		}
	}
	if !c.mimeAllowed(mime) {
		return ImageBedPutOutput{}, ErrImageBedMimeNotAllowed
	}
	key := ImageBedObjectKey(in.Env, in.SpaceID, in.TaskID, in.FileName, in.Body)
	info, err := c.backend.Put(ctx, PutObjectInput{Key: key, ContentType: mime, Body: in.Body})
	if err != nil {
		return ImageBedPutOutput{}, err
	}
	return ImageBedPutOutput{
		ObjectKey: info.Key,
		Bucket:    info.Bucket,
		PublicURL: c.renderPublicURL(info.Key),
		MimeType:  mime,
		SizeBytes: info.SizeBytes,
		Checksum:  info.Checksum,
	}, nil
}

// PutObject uploads bytes to a caller-specified object key. This is the
// "raw" entry point used by the rich-text editor / project material
// pipeline where the caller already has a complete key built from its
// own naming convention (e.g. "artifact/dev/shared/<file>"). Mime
// policy still applies — see AllowedMimePrefixes in config.
func (c *ImageBedClient) PutObject(ctx context.Context, in PutObjectInput) (ObjectInfo, error) {
	if c == nil || c.backend == nil {
		return ObjectInfo{}, ErrImageBedDisabled
	}
	if len(in.Body) == 0 {
		return ObjectInfo{}, fmt.Errorf("image bed: empty body")
	}
	if len(in.Body) > c.max {
		return ObjectInfo{}, ErrImageBedTooLarge
	}
	mime := strings.TrimSpace(in.ContentType)
	if mime == "" {
		mime = http.DetectContentType(in.Body)
	} else if idx := strings.Index(mime, ";"); idx > 0 {
		mime = strings.TrimSpace(mime[:idx])
	}
	if !c.mimeAllowed(mime) {
		return ObjectInfo{}, ErrImageBedMimeNotAllowed
	}
	info, err := c.backend.Put(ctx, PutObjectInput{Key: in.Key, ContentType: mime, ContentDisposition: in.ContentDisposition, Body: in.Body})
	if err != nil {
		return ObjectInfo{}, err
	}
	info.ContentType = mime
	return info, nil
}

// GetObject reads an object from the image-bed bucket. Callers must resolve
// and validate the object key before invoking this method.
func (c *ImageBedClient) GetObject(ctx context.Context, objectKey string) ([]byte, error) {
	if c == nil || c.backend == nil {
		return nil, ErrImageBedDisabled
	}
	return c.backend.Get(ctx, objectKey)
}

// DeleteObject removes a staged image using the same bucket that received it.
func (c *ImageBedClient) DeleteObject(ctx context.Context, objectKey string) error {
	if c == nil || c.backend == nil {
		return ErrImageBedDisabled
	}
	return c.backend.Delete(ctx, objectKey)
}

// PublicURL renders the public URL for a given object key using the
// configured template. Exposed for callers that need to compute a URL
// without re-uploading.
func (c *ImageBedClient) PublicURL(objectKey string) string {
	if c == nil {
		return ""
	}
	return c.renderPublicURL(objectKey)
}

func (c *ImageBedClient) renderPublicURL(objectKey string) string {
	if c.tpl == "" {
		return ""
	}
	return strings.ReplaceAll(c.tpl, "{key}", objectKey)
}

// MimeAllowed reports whether the given MIME type is permitted by this client's
// allow-list. Callers can use this for early validation before reading the full
// file body.
func (c *ImageBedClient) MimeAllowed(mime string) bool {
	return c.mimeAllowed(mime)
}

func (c *ImageBedClient) mimeAllowed(mime string) bool {
	if len(c.allow) == 0 {
		return true
	}
	mime = strings.ToLower(strings.TrimSpace(mime))
	for _, prefix := range c.allow {
		prefix = strings.ToLower(strings.TrimSpace(prefix))
		if prefix == "" {
			continue
		}
		if strings.HasSuffix(prefix, "/") {
			if strings.HasPrefix(mime, prefix) {
				return true
			}
			continue
		}
		if mime == prefix {
			return true
		}
	}
	return false
}

// ErrImageBedTooLarge is returned when an asset exceeds MaxBytes.
var ErrImageBedTooLarge = fmt.Errorf("image bed: asset exceeds max bytes")

// ErrImageBedMimeNotAllowed is returned when an asset's MIME is not in the
// configured allow-list.
var ErrImageBedMimeNotAllowed = fmt.Errorf("image bed: mime not allowed")

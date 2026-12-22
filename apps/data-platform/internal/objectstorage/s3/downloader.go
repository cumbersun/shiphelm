package s3store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gateai_aicp/apps/data-platform/internal/config"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
)

var (
	ErrObjectTooLarge      = errors.New("S3 object exceeds the configured size limit")
	ErrChecksumMismatch    = errors.New("S3 object checksum does not match metadata")
	ErrUnsupportedChecksum = errors.New("S3 object checksum must be SHA-256")
)

type getObjectAPI interface {
	GetObject(ctx context.Context, params *awss3.GetObjectInput, optFns ...func(*awss3.Options)) (*awss3.GetObjectOutput, error)
}

type Options struct {
	MaxFileBytes int64
	TempDir      string
}

type ObjectRef struct {
	Bucket           string
	ObjectKey        string
	ExpectedSize     int64
	ExpectedChecksum string
}

type DownloadedFile struct {
	Path        string
	SizeBytes   int64
	SHA256      string
	ContentType string
	tempDir     string
}

func (f *DownloadedFile) Cleanup() error {
	if f == nil || strings.TrimSpace(f.tempDir) == "" {
		return nil
	}
	dir := f.tempDir
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	f.tempDir = ""
	f.Path = ""
	return nil
}

type Downloader struct {
	client       getObjectAPI
	maxFileBytes int64
	tempDir      string
}

func NewDownloader(ctx context.Context, cfg config.ObjectStorageConfig, opts Options) (*Downloader, error) {
	if opts.MaxFileBytes <= 0 {
		return nil, fmt.Errorf("S3 maximum file size must be positive")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		return nil, fmt.Errorf("S3 region is required")
	}
	loadOptions := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}
	accessKey := strings.TrimSpace(cfg.AccessKey)
	secretKey := strings.TrimSpace(cfg.SecretKey)
	if accessKey != "" || secretKey != "" {
		if accessKey == "" || secretKey == "" {
			return nil, fmt.Errorf("S3 access key and secret key must be configured together")
		}
		loadOptions = append(loadOptions, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return nil, fmt.Errorf("load S3 configuration: %w", err)
	}
	client := awss3.NewFromConfig(awsCfg, func(options *awss3.Options) {
		options.UsePathStyle = cfg.ForcePathStyle
		if endpoint := strings.TrimSpace(cfg.Endpoint); endpoint != "" {
			options.BaseEndpoint = aws.String(endpoint)
		}
	})
	return newDownloader(client, opts)
}

func newDownloader(client getObjectAPI, opts Options) (*Downloader, error) {
	if client == nil {
		return nil, fmt.Errorf("S3 client is required")
	}
	if opts.MaxFileBytes <= 0 {
		return nil, fmt.Errorf("S3 maximum file size must be positive")
	}
	tempDir := strings.TrimSpace(opts.TempDir)
	if tempDir != "" {
		if err := os.MkdirAll(tempDir, 0o700); err != nil {
			return nil, fmt.Errorf("create S3 temporary root: %w", err)
		}
	}
	return &Downloader{
		client: client, maxFileBytes: opts.MaxFileBytes, tempDir: tempDir,
	}, nil
}

func (d *Downloader) Download(ctx context.Context, ref ObjectRef) (*DownloadedFile, error) {
	if d == nil || d.client == nil {
		return nil, fmt.Errorf("S3 downloader is not initialized")
	}
	bucket := strings.TrimSpace(ref.Bucket)
	objectKey := strings.TrimSpace(ref.ObjectKey)
	if bucket == "" || objectKey == "" {
		return nil, fmt.Errorf("S3 bucket and object key are required")
	}
	if ref.ExpectedSize < 0 {
		return nil, fmt.Errorf("expected S3 object size cannot be negative")
	}
	if ref.ExpectedSize > d.maxFileBytes {
		return nil, fmt.Errorf("%w: expected=%d limit=%d", ErrObjectTooLarge, ref.ExpectedSize, d.maxFileBytes)
	}

	response, err := d.client.GetObject(ctx, &awss3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(objectKey)})
	if err != nil {
		return nil, fmt.Errorf("download S3 object %s/%s: %w", bucket, objectKey, err)
	}
	if response == nil || response.Body == nil {
		return nil, fmt.Errorf("download S3 object %s/%s: empty response body", bucket, objectKey)
	}
	defer response.Body.Close()
	if response.ContentLength != nil && *response.ContentLength > d.maxFileBytes {
		return nil, fmt.Errorf("%w: content_length=%d limit=%d", ErrObjectTooLarge, *response.ContentLength, d.maxFileBytes)
	}

	dir, err := os.MkdirTemp(d.tempDir, "codrive-context-file-")
	if err != nil {
		return nil, fmt.Errorf("create isolated S3 temporary directory: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "source")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create S3 temporary file: %w", err)
	}

	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, d.maxFileBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("write S3 temporary file: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close S3 temporary file: %w", closeErr)
	}
	if written > d.maxFileBytes {
		return nil, fmt.Errorf("%w: downloaded=%d limit=%d", ErrObjectTooLarge, written, d.maxFileBytes)
	}
	actualChecksum := hex.EncodeToString(hash.Sum(nil))
	if err := verifySHA256(ref.ExpectedChecksum, actualChecksum); err != nil {
		return nil, err
	}
	cleanup = false
	return &DownloadedFile{
		Path: path, tempDir: dir, SizeBytes: written, SHA256: actualChecksum,
		ContentType: strings.TrimSpace(aws.ToString(response.ContentType)),
	}, nil
}

func verifySHA256(expected, actual string) error {
	expected = strings.ToLower(strings.TrimSpace(strings.Trim(expected, `"`)))
	if expected == "" {
		return nil
	}
	expected = strings.TrimPrefix(expected, "sha256:")
	decoded, err := hex.DecodeString(expected)
	if err != nil || len(decoded) != sha256.Size {
		return fmt.Errorf("%w: %q", ErrUnsupportedChecksum, expected)
	}
	if !strings.EqualFold(expected, actual) {
		return fmt.Errorf("%w: expected=%s actual=%s", ErrChecksumMismatch, expected, actual)
	}
	return nil
}

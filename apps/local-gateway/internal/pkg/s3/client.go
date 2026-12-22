package s3

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Config S3 连接配置
type Config struct {
	Provider        string
	BucketName      string
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	BasePath        string
	BaseURL         string
}

// Client S3 客户端接口
type Client interface {
	UploadFile(key string, body io.Reader, contentType string) (*UploadResult, error)
	FullURL(key string) string
}

// UploadResult 上传结果
type UploadResult struct {
	Key  string
	URL  string
	Size int64
}

type s3Client struct {
	provider string
	client   *s3.Client
	bucket   string
	basePath string
	baseURL  string
}

// NewClient 创建 S3 客户端
func NewClient(ctx context.Context, cfg Config) (Client, error) {
	bucket := strings.TrimSpace(cfg.BucketName)
	region := strings.TrimSpace(cfg.Region)
	accessKey := strings.TrimSpace(cfg.AccessKeyID)
	secretKey := strings.TrimSpace(cfg.SecretAccessKey)
	if bucket == "" || region == "" {
		return nil, fmt.Errorf("bucket 和 region 是必需的")
	}

	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "s3"
	}

	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" && provider == "cos" {
		endpoint = cosEndpointFromRegion(region)
	}

	var awsCfg aws.Config
	var err error
	if accessKey != "" && secretKey != "" {
		fmt.Fprintln(os.Stderr, "[DEBUG S3] 使用静态凭证")
		awsCfg = aws.Config{
			Region:      region,
			Credentials: credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		}
	} else {
		fmt.Fprintf(os.Stderr, "[DEBUG S3] 未设置 AK/SK，将使用 AWS 默认凭证链\n")
		awsCfg, err = awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
		if err != nil {
			return nil, fmt.Errorf("加载 AWS 默认配置失败: %w", err)
		}
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.UsePathStyle = false
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	})

	return &s3Client{
		provider: provider,
		client:   client,
		bucket:   bucket,
		basePath: cleanBasePath(cfg.BasePath),
		baseURL:  strings.TrimSuffix(cfg.BaseURL, "/"),
	}, nil
}

func cosEndpointFromRegion(region string) string {
	region = strings.TrimSpace(region)
	if region == "" {
		return ""
	}
	return "https://cos." + region + ".myqcloud.com"
}

func cleanBasePath(value string) string {
	value = cleanObjectKey(value)
	if value == "file" {
		return ""
	}
	return strings.Trim(value, "/")
}

func cleanObjectKey(value string) string {
	return strings.TrimSpace(value)
}

// UploadFile 上传文件到 S3，失败时自动重试
func (c *s3Client) UploadFile(key string, body io.Reader, contentType string) (*UploadResult, error) {
	key = c.withBasePath(key)
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}

	const maxRetries = 3
	var lastErr error
	for attempt := 1; attempt <= maxRetries; attempt++ {
		if attempt > 1 {
			backoff := time.Duration(attempt-1) * 2 * time.Second
			fmt.Fprintf(os.Stderr, "[S3] 上传重试 %d/%d，等待 %v 后重试: %v\n", attempt, maxRetries, backoff, lastErr)
			time.Sleep(backoff)
		}

		_, err = c.client.PutObject(context.Background(), &s3.PutObjectInput{
			Bucket:      aws.String(c.bucket),
			Key:         aws.String(key),
			Body:        bytes.NewReader(data),
			ContentType: aws.String(contentType),
		})
		if err == nil {
			return &UploadResult{
				Key:  key,
				URL:  c.FullURL(key),
				Size: int64(len(data)),
			}, nil
		}
		lastErr = err
	}

	return nil, fmt.Errorf("上传失败，已重试 %d 次: %w", maxRetries, lastErr)
}

func (c *s3Client) withBasePath(key string) string {
	key = cleanObjectKey(key)
	if c == nil || c.basePath == "" {
		return key
	}
	if key == "" {
		return c.basePath
	}
	if strings.HasPrefix(key, c.basePath+"/") {
		return key
	}
	return c.basePath + "/" + key
}

// FullURL 返回文件的完整 URL
func (c *s3Client) FullURL(key string) string {
	if c.baseURL != "" {
		return c.baseURL + "/" + key
	}
	return "https://" + c.bucket + ".s3.amazonaws.com/" + key
}

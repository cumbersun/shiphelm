package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

type S3Config struct {
	Provider string
	Bucket   string
	Region   string
	Endpoint string
	BaseURL  string
	// AccessKey and SecretKey are only used by the legacy COS provider.
	// S3 resolves its credentials through the AWS SDK default chain.
	AccessKey string
	SecretKey string
	BasePath  string
}

type S3Client struct {
	provider string
	bucket   string
	basePath string
	client   *s3.Client
	presign  *s3.PresignClient
}

func NewS3Client(cfg S3Config) (*S3Client, error) {
	bucket := strings.TrimSpace(cfg.Bucket)
	region := strings.TrimSpace(cfg.Region)
	accessKey := strings.TrimSpace(cfg.AccessKey)
	secretKey := strings.TrimSpace(cfg.SecretKey)
	if bucket == "" || region == "" {
		return nil, fmt.Errorf("object storage requires bucket and region")
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "s3"
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = strings.TrimSpace(cfg.BaseURL)
	}
	if endpoint == "" && provider == "cos" {
		endpoint = COSEndpointFromRegion(region)
	}
	var awsCfg aws.Config
	var err error
	if provider == "cos" && accessKey != "" && secretKey != "" {
		awsCfg = aws.Config{
			Region:      region,
			Credentials: credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		}
	} else {
		awsCfg, err = LoadS3AWSConfig(context.Background(), region)
		if err != nil {
			return nil, fmt.Errorf("load aws default config: %w", err)
		}
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.UsePathStyle = false
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	})
	return &S3Client{
		provider: provider,
		bucket:   bucket,
		basePath: cleanBasePath(cfg.BasePath),
		client:   client,
		presign:  s3.NewPresignClient(client),
	}, nil
}

// LoadS3AWSConfig is shared by backend S3 consumers, including Console.
// It uses the AWS default credential chain and discovers Nimbus's mounted
// Roles Anywhere profile when AWS_CONFIG_FILE has not been explicitly set.
func LoadS3AWSConfig(ctx context.Context, region string) (aws.Config, error) {
	return loadS3AWSConfig(ctx, region, "/opt/aws-roles-anywhere/config/config")
}

func loadS3AWSConfig(ctx context.Context, region, mountedConfigFile string) (aws.Config, error) {
	options := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}
	// Nimbus mounts the Roles Anywhere profile outside ~/.aws. Respect an
	// explicit AWS_CONFIG_FILE; otherwise discover the platform-mounted file.
	if strings.TrimSpace(os.Getenv("AWS_CONFIG_FILE")) == "" {
		if _, err := os.Stat(mountedConfigFile); err == nil {
			options = append(options, awsconfig.WithSharedConfigFiles([]string{mountedConfigFile}))
		} else if !errors.Is(err, os.ErrNotExist) {
			return aws.Config{}, fmt.Errorf("stat Roles Anywhere configuration: %w", err)
		}
	}
	return awsconfig.LoadDefaultConfig(ctx, options...)
}

func COSEndpointFromRegion(region string) string {
	region = strings.TrimSpace(region)
	if region == "" {
		return ""
	}
	return fmt.Sprintf("https://cos.%s.myqcloud.com", region)
}

func (c *S3Client) Put(ctx context.Context, input PutObjectInput) (ObjectInfo, error) {
	key := c.withBasePath(input.Key)
	if key == "" {
		return ObjectInfo{}, fmt.Errorf("object key is required")
	}
	request := &s3.PutObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(input.Body),
		ContentType: aws.String(strings.TrimSpace(input.ContentType)),
	}
	if disposition := strings.TrimSpace(input.ContentDisposition); disposition != "" {
		request.ContentDisposition = aws.String(disposition)
	}
	_, err := c.client.PutObject(ctx, request)
	if err != nil {
		return ObjectInfo{}, err
	}
	sum := sha256.Sum256(input.Body)
	return ObjectInfo{
		Provider:    c.provider,
		Bucket:      c.bucket,
		Key:         key,
		BasePath:    c.basePath,
		ContentType: strings.TrimSpace(input.ContentType),
		SizeBytes:   int64(len(input.Body)),
		Checksum:    "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}

func (c *S3Client) ArtifactCleanupScope() (string, string) { return c.bucket, c.basePath }

func (c *S3Client) Get(ctx context.Context, key string) ([]byte, error) {
	originalKey := cleanObjectKey(key)
	key = c.withBasePath(originalKey)
	resp, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil && originalKey != "" && originalKey != key {
		resp, err = c.client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(c.bucket),
			Key:    aws.String(originalKey),
		})
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

func (c *S3Client) Delete(ctx context.Context, key string) error {
	key = c.withBasePath(key)
	if key == "" {
		return fmt.Errorf("object key is required")
	}
	_, err := c.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(c.bucket), Key: aws.String(key)})
	return err
}

func (c *S3Client) List(ctx context.Context, prefix string) ([]ListedObject, error) {
	prefix = c.withBasePath(prefix)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	objects := make([]ListedObject, 0)
	paginator := s3.NewListObjectsV2Paginator(c.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(c.bucket),
		Prefix: aws.String(prefix),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Contents {
			key := strings.TrimSpace(aws.ToString(item.Key))
			if key == "" || strings.HasSuffix(key, "/") {
				continue
			}
			objects = append(objects, ListedObject{Key: key, SizeBytes: aws.ToInt64(item.Size)})
		}
	}
	return objects, nil
}

func (c *S3Client) SignURL(ctx context.Context, key string, ttlSeconds int) (string, error) {
	key = cleanObjectKey(key)
	if ttlSeconds <= 0 {
		ttlSeconds = 300
	}
	resp, err := c.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(time.Duration(ttlSeconds)*time.Second))
	if err != nil {
		return "", err
	}
	return resp.URL, nil
}

func (c *S3Client) SignDownloadURL(ctx context.Context, key string, ttlSeconds int, contentDisposition, contentType string) (string, error) {
	key = cleanObjectKey(key)
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	if ttlSeconds <= 0 {
		ttlSeconds = 300
	}
	input := &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	}
	if contentDisposition = strings.TrimSpace(contentDisposition); contentDisposition != "" {
		input.ResponseContentDisposition = aws.String(contentDisposition)
	}
	if contentType = strings.TrimSpace(contentType); contentType != "" {
		input.ResponseContentType = aws.String(contentType)
	}
	resp, err := c.presign.PresignGetObject(ctx, input, s3.WithPresignExpires(time.Duration(ttlSeconds)*time.Second))
	if err != nil {
		return "", err
	}
	return resp.URL, nil
}

func (c *S3Client) withBasePath(key string) string {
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

func cleanBasePath(value string) string {
	value = cleanObjectKey(value)
	if value == "file" {
		return ""
	}
	return strings.Trim(value, "/")
}

// PresignPut 生成一次性的预签名 PUT 请求。Content-Type 与 Content-Length 都进签名，
// Agent 必须原样发送，既防止用申请到的地址传另一个文件，也防止超出声明大小。
func (c *S3Client) PresignPut(ctx context.Context, input PresignPutInput) (PreparedUpload, error) {
	key := c.withBasePath(input.Key)
	if key == "" {
		return PreparedUpload{}, fmt.Errorf("object key is required")
	}
	if input.SizeBytes <= 0 {
		return PreparedUpload{}, fmt.Errorf("object size must be positive")
	}
	contentType := strings.TrimSpace(input.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	ttlSeconds := normalizePresignTTL(input.TTLSeconds)
	expiresAt := time.Now().UTC().Add(time.Duration(ttlSeconds) * time.Second)
	resp, err := c.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(c.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(input.SizeBytes),
	}, s3.WithPresignExpires(time.Duration(ttlSeconds)*time.Second))
	if err != nil {
		return PreparedUpload{}, err
	}
	headers := map[string]string{
		"Content-Type":   contentType,
		"Content-Length": strconv.FormatInt(input.SizeBytes, 10),
	}
	// 签名覆盖到的其余头必须一并交给 Agent，漏一条就是 403（对标 Linear 的
	// "ensure all headers are sent verbatim"）。Host 由 URL 决定，不下发。
	for name, values := range resp.SignedHeader {
		if len(values) == 0 {
			continue
		}
		canonical := http.CanonicalHeaderKey(name)
		if canonical == "Host" {
			continue
		}
		headers[canonical] = values[0]
	}
	return PreparedUpload{
		Method:    resp.Method,
		URL:       resp.URL,
		Headers:   headers,
		ExpiresAt: expiresAt,
		Provider:  c.provider,
		Bucket:    c.bucket,
		Key:       key,
	}, nil
}

// StatObject 读取对象元数据，用于 complete 阶段确认 Agent 真的把文件传上来了、
// 且大小与声明一致。不拉取正文——直传的意义就是正文不经过 Backend 内存。
func (c *S3Client) StatObject(ctx context.Context, key string) (ObjectStat, error) {
	// withBasePath 幂等：DB 里存的已经是加过前缀的 key，重复调用不会叠加前缀。
	fullKey := c.withBasePath(key)
	if fullKey == "" {
		return ObjectStat{}, fmt.Errorf("object key is required")
	}
	out, err := c.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(fullKey),
	})
	if err != nil {
		var notFound *s3types.NotFound
		var noSuchKey *s3types.NoSuchKey
		if errors.As(err, &notFound) || errors.As(err, &noSuchKey) {
			return ObjectStat{}, ErrObjectNotFound
		}
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) {
			switch apiErr.ErrorCode() {
			case "NotFound", "NoSuchKey", "404":
				return ObjectStat{}, ErrObjectNotFound
			}
		}
		return ObjectStat{}, err
	}
	stat := ObjectStat{
		ContentType: strings.TrimSpace(aws.ToString(out.ContentType)),
		SizeBytes:   aws.ToInt64(out.ContentLength),
	}
	// 仅当上传方带了 SHA-256 校验和元数据时才有值；没有就留空，由调用方跳过比对。
	if encoded := strings.TrimSpace(aws.ToString(out.ChecksumSHA256)); encoded != "" {
		if raw, decodeErr := base64.StdEncoding.DecodeString(encoded); decodeErr == nil {
			stat.Checksum = "sha256:" + hex.EncodeToString(raw)
		}
	}
	return stat, nil
}

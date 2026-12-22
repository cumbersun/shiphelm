package console

import (
	"context"
	"errors"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type gatewayS3 struct {
	client *s3.Client
	bucket string
}

// Use an independent client without ObjectStorage.BasePath: gateway keys are bucket-root keys.
func NewGatewayFiles(ctx context.Context, c config.ObjectStorageConf) (GatewayFiles, string, error) {
	if !c.Enabled || c.Bucket == "" || c.Region == "" || strings.EqualFold(c.Provider, "local") {
		return nil, "", problem(503, "STORAGE_UNAVAILABLE", "请在 Nacos 配置 Console.Storage 的 Enabled、Bucket 和 Region")
	}
	// Static S3 keys in legacy configuration must not override the server role.
	cfg, err := storage.LoadS3AWSConfig(ctx, c.Region)
	if err != nil {
		return nil, "", err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if c.Endpoint != "" {
			o.BaseEndpoint = aws.String(c.Endpoint)
		}
	})
	return &gatewayS3{client: client, bucket: c.Bucket}, c.Bucket, nil
}
func (s *gatewayS3) List(ctx context.Context, prefix, token string) (FilePage, error) {
	in := &s3.ListObjectsV2Input{Bucket: aws.String(s.bucket), Prefix: aws.String(prefix), MaxKeys: aws.Int32(100)}
	if token != "" {
		in.ContinuationToken = aws.String(token)
	}
	out, err := s.client.ListObjectsV2(ctx, in)
	if err != nil {
		return FilePage{}, err
	}
	result := FilePage{Items: []StoredFile{}, NextToken: aws.ToString(out.NextContinuationToken)}
	for _, item := range out.Contents {
		key := aws.ToString(item.Key)
		if !strings.HasPrefix(key, prefix) || strings.HasSuffix(key, "/") {
			continue
		}
		modified := ""
		if item.LastModified != nil {
			modified = item.LastModified.UTC().Format(time.RFC3339)
		}
		result.Items = append(result.Items, StoredFile{Key: key, Size: aws.ToInt64(item.Size), Modified: modified})
	}
	// ListObjectsV2 omits user metadata. Read each object's current attributes together.
	group, readCtx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for i := range result.Items {
		item := &result.Items[i]
		group.Go(func() error {
			head, err := s.client.HeadObject(readCtx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(item.Key)})
			if err != nil {
				var api smithy.APIError
				if errors.As(err, &api) && (api.ErrorCode() == "NotFound" || api.ErrorCode() == "NoSuchKey") {
					item.Key = ""
					return nil
				}
				return err
			}
			item.Version, _ = url.QueryUnescape(head.Metadata["version"])
			if id, err := uuid.Parse(head.Metadata["operator-id"]); err == nil {
				item.OperatorID = id.String()
			}
			if head.ContentLength != nil {
				item.Size = *head.ContentLength
			}
			if head.LastModified != nil {
				item.Modified = head.LastModified.UTC().Format(time.RFC3339)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return FilePage{}, err
	}
	result.Items = slices.DeleteFunc(result.Items, func(item StoredFile) bool { return item.Key == "" })
	return result, nil
}
func (s *gatewayS3) Put(ctx context.Context, key string, body io.ReadSeeker, size int64, overwrite bool, metadata UploadMetadata) error {
	in := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), Body: body, ContentLength: aws.Int64(size), ContentType: aws.String("application/octet-stream")}
	in.Metadata = map[string]string{"version": url.QueryEscape(metadata.Version), "operator-id": metadata.OperatorID}
	// Atomic conditional create prevents silently replacing objects absent from the current page.
	if !overwrite {
		in.IfNoneMatch = aws.String("*")
	}
	_, err := s.client.PutObject(ctx, in)
	return err
}
func (s *gatewayS3) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, 0, err
	}
	return out.Body, aws.ToInt64(out.ContentLength), nil
}
func (s *gatewayS3) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return err
}
